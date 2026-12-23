# User Guide

This guide provides step-by-step instructions for setting up and using the
local-csi-driver, including installing Helm, creating a StorageClass, and
deploying a StatefulSet.

For an explanation of the deployed components, CSI request flows, volume
lifecycle, and recovery behavior, see
[Architecture](architecture.md). The complete documentation index is available
in [Documentation](README.md).

## Prerequisites

Before proceeding, ensure you have the following installed:

- A Linux Kubernetes cluster with eligible local NVMe devices
- A `kubectl` version compatible with the cluster
- Helm 3

## Installing Helm

To install Helm, please follow the official [Helm installation guide](https://helm.sh/docs/intro/install/).

## Installing local-csi-driver

Find the latest release by navigating to
<https://github.com/Azure/local-csi-driver/releases/latest>.

Substitute the release name (without the 'v' prefix) in the Helm install command
below:

   ```sh
   helm install local-csi-driver oci://localcsidriver.azurecr.io/acstor/charts/local-csi-driver --version <release> --namespace kube-system
   ```

Only one instance of local-csi-driver can be installed per cluster.

Helm chart values are documented in: [Helm chart
README](../charts/latest/README.md).

### RAID Configuration

By default, the driver uses **LVM RAID** to create a striped (RAID 0) logical
volume across all available NVMe devices. This provides excellent performance
without additional configuration.

Alternatively, you can enable **mdadm-based RAID** (experimental) which creates
a traditional software RAID 0 array with LVM layered on top:

> [!WARNING]
> mdadm RAID support is **experimental** and may change in future releases.
> Once enabled, migrating away from mdadm-based RAID is not straightforward
> and may require manual intervention.

```sh
helm install local-csi-driver oci://localcsidriver.azurecr.io/acstor/charts/local-csi-driver --version <release> --namespace kube-system --set raid.enabled=true
```

When `raid.enabled=true`, an init container will automatically:

- Detect unused NVMe devices on each node
- Create a RAID 0 array using **mdadm** (if 2+ devices are available)
- Layer LVM on top of the RAID device for volume management

For more details on RAID configuration, see the [Helm chart README](../charts/latest/README.md#raid-configuration).

### Disk Selection

The driver discovers NVMe devices on each node and uses a filter to decide which
of them are eligible for LVM physical volumes. The filter combines a built-in
set of defaults with any addon values you provide via `diskSelection.*` in the
Helm chart. Addon values are **appended** to the defaults.

By default the extra lists are empty, so only the built-in defaults are used:

- **Path prefix** - default: `/dev/nvme`
- **Model** - defaults: `Microsoft NVMe Direct Disk`,
  `Microsoft NVMe Direct Disk v2`, `Amazon EC2 NVMe Instance Storage`
- **Type** - default: `disk`

If your nodes expose NVMe disks with a model, path prefix or type not covered
by the defaults, add the addon value(s) at install time:

```sh
helm install local-csi-driver oci://localcsidriver.azurecr.io/acstor/charts/local-csi-driver \
  --version <release> --namespace kube-system \
  --set 'diskSelection.addonModels={Contoso NVMe Disk,Contoso NVMe Disk v2}'
```

If the driver is already installed, addon value(s) for model, path prefix or
type can be added through helm upgrade:

```sh
helm upgrade local-csi-driver oci://localcsidriver.azurecr.io/acstor/charts/local-csi-driver \
  --version <release> --namespace kube-system --reuse-values \
  --set 'diskSelection.addonModels={Contoso NVMe Disk,Contoso NVMe Disk v2}'
```

For more details and examples, see the [Helm chart README](../charts/latest/README.md#disk-selection).

## Creating a StorageClass

To create a StorageClass for the local-csi-driver, apply the following YAML:

```yaml
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: local
provisioner: localdisk.csi.acstor.io
reclaimPolicy: Delete
volumeBindingMode: WaitForFirstConsumer
allowVolumeExpansion: true
```

### StorageClass Parameters

The StorageClass supports the following optional parameters:

- `volumeGroup`: Specifies a custom LVM volume group name. If not specified,
  defaults to `containerstorage`.

Example with custom volume group:

```yaml
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: local-custom-vg
provisioner: localdisk.csi.acstor.io
reclaimPolicy: Delete
volumeBindingMode: WaitForFirstConsumer
allowVolumeExpansion: true
parameters:
  volumeGroup: "my-custom-vg"
```

Save this YAML to a file (e.g., `storageclass.yaml`) and apply it:

```sh
kubectl apply -f storageclass.yaml
```

> [!TIP]
> To maximize performance, local-csi-driver automatically stripes data
> across all available local NVMe disks on a per-VM basis. Striping is a
> technique where data is divided into small chunks and evenly written across
> multiple disks simultaneously, which increases throughput and improves overall
> I/O performance. This behavior is enabled by default and cannot be disabled.

### Advanced StorageClass Parameters

The local-csi-driver supports several optional parameters in the StorageClass:

| Parameter                               | Description                                               | Values                       | Default                              |
|-----------------------------------------|-----------------------------------------------------------|------------------------------|--------------------------------------|
| `localdisk.csi.acstor.io/failover-mode` | Controls pod scheduling behavior in hyperconverged setups | `availability`, `durability` | Not set (defaults to `availability`) |

#### Failover Modes

When using hyperconverged storage (storage and compute on the same nodes),
the `failover-mode` parameter controls how pods are scheduled:

- **availability**: Uses preferred node affinity. Pods prefer to be scheduled
  on nodes with the current local volume but can be placed elsewhere if that
  node is unavailable. This prioritizes Pod availability over data retention.
  The driver creates a new empty volume on the failover node.

- **durability**: Uses required node affinity.
  Pods must be scheduled on the node with the current local volume and remain
  Pending while that node is unavailable. This preserves access to the existing
  local data at the cost of workload availability.

Example StorageClass with failover mode:

```yaml
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata:
  name: local-availability
provisioner: localdisk.csi.acstor.io
parameters:
  localdisk.csi.acstor.io/failover-mode: "availability"
reclaimPolicy: Delete
volumeBindingMode: WaitForFirstConsumer
allowVolumeExpansion: true
```

## Creating a StatefulSet

To create a StatefulSet using the StorageClass, apply the following YAML:

```yaml
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: statefulset-lcd-lvm
  labels:
    app: busybox
spec:
  podManagementPolicy: Parallel
  replicas: 10
  template:
    metadata:
      labels:
        app: busybox
    spec:
      nodeSelector:
        "kubernetes.io/os": linux
      containers:
        - name: statefulset-lcd
          image: mcr.microsoft.com/azurelinux/busybox:1.36
          command:
            - "/bin/sh"
            - "-c"
            - set -euo pipefail; trap exit TERM; while true; do date -u +"%Y-%m-%dT%H:%M:%SZ" | tee -a /mnt/lcd/outfile; sleep 1; done
          volumeMounts:
            - name: ephemeral-storage
              mountPath: /mnt/lcd
      volumes:
        - name: ephemeral-storage
          ephemeral:
            volumeClaimTemplate:
              spec:
                resources:
                  requests:
                    storage: 10Gi
                volumeMode: Filesystem
                accessModes:
                  - ReadWriteOnce
                storageClassName: local
  updateStrategy:
    type: RollingUpdate
  selector:
    matchLabels:
      app: busybox
```

Save this YAML to a file (e.g., `statefulset.yaml`) and apply it:

```sh
kubectl apply -f statefulset.yaml
```

## Guidance on Ephemeral Annotation

By default, the local-csi-driver only permits the use of generic ephemeral
volumes. If you want to use a persistent volume claim that is not linked to the
lifecycle of the pod, you need to add the
`localdisk.csi.acstor.io/accept-ephemeral-storage: "true"` annotation to the
PersistentVolumeClaim. Note: The data on the volume is local to the node and
will be lost if the node is deleted or the pod is moved to another node.

```yaml
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: statefulset-lcd-lvm-annotation
  labels:
    app: busybox
spec:
  podManagementPolicy: Parallel  # default is OrderedReady
  serviceName: statefulset-lcd
  replicas: 10
  template:
    metadata:
      labels:
        app: busybox
    spec:
      nodeSelector:
        "kubernetes.io/os": linux
      containers:
        - name: statefulset-lcd
          image: mcr.microsoft.com/azurelinux/busybox:1.36
          command:
            - "/bin/sh"
            - "-c"
            - set -euo pipefail; trap exit TERM; while true; do date -u +"%Y-%m-%dT%H:%M:%SZ" >> /mnt/lcd/outfile; sleep 1; done
          volumeMounts:
            - name: persistent-storage
              mountPath: /mnt/lcd
  updateStrategy:
    type: RollingUpdate
  selector:
    matchLabels:
      app: busybox
  volumeClaimTemplates:
    - metadata:
        name: persistent-storage
        annotations:
          localdisk.csi.acstor.io/accept-ephemeral-storage: "true"
      spec:
        accessModes: ["ReadWriteOnce"]
        storageClassName: local
        resources:
          requests:
            storage: 10Gi
```

## Limitations

### Cluster Autoscaler scale-up for local NVMe capacity

When no existing node has enough local NVMe capacity for a Pending pod's
volume, the [Cluster Autoscaler](https://github.com/kubernetes/autoscaler)
adds a node only if a `CSIStorageCapacity` matches its template node.
Otherwise it emits `NotTriggerScaleUp` (for example,
`node(s) did not have enough free storage`).

With Cluster Autoscaler v1.33.5+, v1.34.4+, v1.35.1+, or v1.36.0+, the Helm
chart provides these objects for StorageClasses that exist when the release is
installed or upgraded, so upgrade the release (for example, with
`helm upgrade`) after creating a StorageClass. See
[Cluster Autoscaler template node capacity][ca-template-node].

[ca-template-node]: ../charts/latest/README.md#cluster-autoscaler-template-node-capacity

#### Workaround for older Cluster Autoscaler versions

For workloads that run one pod per node, add a required pod anti-affinity on
`kubernetes.io/hostname`. This forces the autoscaler to make scale-up
decisions based on placement constraints rather than storage capacity, which
avoids the limitation:

```yaml
affinity:
  podAntiAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - labelSelector:
          matchLabels:
            app: <your-app-label>
        topologyKey: kubernetes.io/hostname
```

## FAQ

### Why is my PVC stuck in `Pending` when I set `spec.nodeName` on the Pod?

The default StorageClass for local-csi-driver uses
`volumeBindingMode: WaitForFirstConsumer`, which delays PVC binding and volume
provisioning until a Pod that consumes the PVC is scheduled. Binding is
triggered by the Kubernetes scheduler so that the volume can be placed on the
same node where the Pod will run.

If you set `spec.nodeName` directly on the Pod, the scheduler is bypassed and
never signals the storage system to bind the PVC. As a result, the PVC remains
`Pending` indefinitely and the Pod cannot start. This is documented in the
upstream Kubernetes [volume binding mode][k8s-vbm] reference:

> If you choose to use `WaitForFirstConsumer`, do not use `nodeName` in the Pod
> spec to specify node affinity. If `nodeName` is used in this case, the
> scheduler will be bypassed and PVC will remain in pending state.

To pin a Pod to a specific node while still using `WaitForFirstConsumer`, use
`nodeSelector` or `nodeAffinity` so the scheduler still runs and triggers PVC
binding. For example, with `nodeSelector`:

```yaml
spec:
  nodeSelector:
    kubernetes.io/hostname: <node-name>
```

Or, equivalently, with `nodeAffinity`:

```yaml
spec:
  affinity:
    nodeAffinity:
      requiredDuringSchedulingIgnoredDuringExecution:
        nodeSelectorTerms:
          - matchExpressions:
              - key: kubernetes.io/hostname
                operator: In
                values:
                  - <node-name>
```

[k8s-vbm]: https://kubernetes.io/docs/concepts/storage/storage-classes/#volume-binding-mode

## Uninstalling local-csi-driver

To uninstall local-csi-driver, apply the following steps:

1. Clean up storage resources. You must first delete all PersistentVolumeClaims
   and/or PersistentVolumes.

2. Delete your storage class. Run the following command:

   ```sh
   kubectl delete storageclass $storageClassName
   ```

3. Uninstall local-csi-driver. Run the following command:

   ```sh
   helm uninstall local-csi-driver -n kube-system
   ```
