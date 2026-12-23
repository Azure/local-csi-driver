// Copyright (c) Microsoft Corporation.
// Licensed under the MIT License.

package helm_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

func TestTemplateNodeCapacity(t *testing.T) {
	testEnv := &envtest.Environment{}
	cfg, err := testEnv.Start()
	if err != nil {
		t.Fatalf("start envtest (run make test-helm to install envtest binaries): %v", err)
	}
	t.Cleanup(func() {
		if err := testEnv.Stop(); err != nil {
			t.Errorf("stop envtest: %v", err)
		}
	})
	clientset, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "test"}}
	if _, err := clientset.CoreV1().Namespaces().Create(t.Context(), namespace, metav1.CreateOptions{}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	for name, provisioner := range map[string]string{
		"local":       "localdisk.csi.acstor.io",
		"local-xfs":   "localdisk.csi.acstor.io",
		"managed-csi": "disk.csi.azure.com",
	} {
		storageClass := &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: name}, Provisioner: provisioner}
		if _, err := clientset.StorageV1().StorageClasses().Create(t.Context(), storageClass, metav1.CreateOptions{}); err != nil {
			t.Fatalf("create StorageClass %s: %v", name, err)
		}
	}

	// Helm lookup needs a cluster connection, so render against the envtest API server.
	user, err := testEnv.AddUser(envtest.User{Name: "helm", Groups: []string{"system:masters"}}, nil)
	if err != nil {
		t.Fatalf("add envtest user: %v", err)
	}
	kubeconfig, err := user.KubeConfig()
	if err != nil {
		t.Fatalf("create kubeconfig: %v", err)
	}
	kubeconfigPath := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(kubeconfigPath, kubeconfig, 0o600); err != nil {
		t.Fatalf("write kubeconfig: %v", err)
	}

	type capacityObject struct {
		storageClass string
		topology     metav1.LabelSelector
	}
	topology := func(nodeSelector map[string]string, expressions ...metav1.LabelSelectorRequirement) metav1.LabelSelector {
		matchLabels := map[string]string{"cluster-autoscaler.kubernetes.io/template-node": "true"}
		maps.Copy(matchLabels, nodeSelector)
		return metav1.LabelSelector{MatchLabels: matchLabels, MatchExpressions: slices.Concat(expressions, []metav1.LabelSelectorRequirement{
			{Key: "kubernetes.io/os", Operator: metav1.LabelSelectorOpIn, Values: []string{"linux"}},
			{Key: "kubernetes.io/arch", Operator: metav1.LabelSelectorOpIn, Values: []string{"amd64", "arm64"}},
		})}
	}
	nvme := map[string]string{"storage": "nvme"}
	agentPool := metav1.LabelSelectorRequirement{Key: "kubernetes.azure.com/agentpool", Operator: metav1.LabelSelectorOpIn, Values: []string{"nvme"}}
	instanceType := metav1.LabelSelectorRequirement{Key: "node.kubernetes.io/instance-type", Operator: metav1.LabelSelectorOpIn, Values: []string{"Standard_L8s_v3"}}
	nvmeExists := metav1.LabelSelectorRequirement{Key: "example.com/nvme", Operator: metav1.LabelSelectorOpExists}

	tests := []struct {
		name       string
		values     string
		capacities map[string]capacityObject
	}{
		{name: "enabled", capacities: map[string]capacityObject{
			"csi-local-template-node-local-0":     {"local", topology(nil)},
			"csi-local-template-node-local-xfs-0": {"local-xfs", topology(nil)},
		}},
		{
			name:       "disabled",
			values:     "templateNodeCapacity:\n  enabled: false\n",
			capacities: map[string]capacityObject{},
		},
		{
			name: "preferred node affinity only",
			values: `daemonset:
  nodeAffinity:
    preferredDuringSchedulingIgnoredDuringExecution:
    - weight: 1
      preference:
        matchExpressions:
        - {key: storage, operator: In, values: [nvme]}
`,
			capacities: map[string]capacityObject{
				"csi-local-template-node-local-0":     {"local", topology(nil)},
				"csi-local-template-node-local-xfs-0": {"local-xfs", topology(nil)},
			},
		},
		{
			// Label selectors do not support Gt, so that term is skipped; matchFields is ignored.
			name: "daemonset node selection",
			values: `daemonset:
  nodeSelector:
    storage: nvme
  nodeAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      nodeSelectorTerms:
      - matchExpressions:
        - {key: kubernetes.azure.com/agentpool, operator: In, values: [nvme]}
        - {key: example.com/nvme, operator: Exists}
      - matchExpressions:
        - {key: node.kubernetes.io/instance-type, operator: In, values: [Standard_L8s_v3]}
      - matchExpressions:
        - {key: example.com/disks, operator: Gt, values: ["1"]}
      - matchFields:
        - {key: metadata.name, operator: In, values: [node-a]}
`,
			capacities: map[string]capacityObject{
				"csi-local-template-node-local-0":     {"local", topology(nvme, agentPool, nvmeExists)},
				"csi-local-template-node-local-1":     {"local", topology(nvme, instanceType)},
				"csi-local-template-node-local-3":     {"local", topology(nvme)},
				"csi-local-template-node-local-xfs-0": {"local-xfs", topology(nvme, agentPool, nvmeExists)},
				"csi-local-template-node-local-xfs-1": {"local-xfs", topology(nvme, instanceType)},
				"csi-local-template-node-local-xfs-3": {"local-xfs", topology(nvme)},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			capacities := map[string]capacityObject{}
			for _, resource := range render(t, tt.values, "--dry-run=server", "--kubeconfig", kubeconfigPath) {
				var rendered struct {
					metav1.TypeMeta
					Capacity string `json:"capacity"`
				}
				if err := json.Unmarshal(resource, &rendered); err != nil {
					t.Fatalf("decode type: %v", err)
				}
				if rendered.Kind != "CSIStorageCapacity" {
					continue
				}
				var capacity storagev1.CSIStorageCapacity
				if err := json.Unmarshal(resource, &capacity); err != nil {
					t.Fatalf("decode CSIStorageCapacity: %v", err)
				}
				if capacity.NodeTopology == nil {
					t.Fatalf("%s: nodeTopology is missing", capacity.Name)
				}
				capacities[capacity.Name] = capacityObject{capacity.StorageClassName, *capacity.NodeTopology}
				// Checked as rendered because decoding clamps 8Ei to the int64 maximum.
				if rendered.Capacity != "8Ei" {
					t.Errorf("%s: capacity = %q, want 8Ei", capacity.Name, rendered.Capacity)
				}
				// Offline manifest validation cannot render these objects, so validate them server-side.
				dryRun := metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}}
				if _, err := clientset.StorageV1().CSIStorageCapacities(capacity.Namespace).Create(t.Context(), &capacity, dryRun); err != nil {
					t.Errorf("%s: API server rejected object: %v", capacity.Name, err)
				}
			}
			if !reflect.DeepEqual(capacities, tt.capacities) {
				t.Errorf("template node capacities = %+v, want %+v", capacities, tt.capacities)
			}
		})
	}
}
