# How to Deploy Piraeus Datastore on Kubermatic Kubernetes Platform

This guide shows you how to provide storage devices for Piraeus Datastore on user clusters that
[Kubermatic Kubernetes Platform] (KKP) manages with the KubeVirt provider.

To complete this guide, you should be familiar with:

* editing `MachineDeployment` resources in KKP.
* using the `kubectl` and `virtctl` command line tools with the KubeVirt infrastructure cluster.
* editing `LinstorSatelliteConfiguration` resources.

## Install Kernel Headers on Rocky Linux Worker Nodes

The Rocky Linux images that KKP uses do not include the `kernel-devel` package. To build DRBD® from source, install the
kernel headers as described in [Installing Linux Kernel Headers](./install-kernel-headers.md), for example with a
custom `OperatingSystemProfile` for the `MachineDeployment`.

The Rocky Linux repositories provide `kernel-devel` packages only for the current minor release. If a node runs a kernel
of an older minor release, update the node to the current kernel, or use a DRBD Module Loader image with pre-built
modules, as described in [How to Configure the DRBD Module Loader](./drbd-loader.md).

## Attach Storage Devices to the Worker VMs

The `MachineDeployment` of the KubeVirt provider has a `secondaryDisks` field. The KKP machine-controller creates these
disks from the same image as the primary disk, as reported in [machine-controller#2150]. Therefore, the disks contain a
copy of the operating system and are not suitable as LINSTOR storage devices.

Instead, attach a blank disk to each worker VM in the KubeVirt infrastructure cluster. To attach a disk to a running VM,
enable the `HotplugVolumes` feature gate in KubeVirt.

For each worker VM, create a blank `DataVolume` in the namespace of the user cluster, `cluster-<cluster-id>`:

```yaml
apiVersion: cdi.kubevirt.io/v1beta1
kind: DataVolume
metadata:
  name: <vm-name>-linstor
  namespace: cluster-<cluster-id>
spec:
  source:
    blank: {}
  storage:
    accessModes: [ReadWriteOnce]
    resources:
      requests:
        storage: 10Gi
```

Then attach the `DataVolume` to the VM:

```
$ virtctl addvolume <vm-name> -n cluster-<cluster-id> --volume-name=<vm-name>-linstor --serial=linstor0 --persist
```

The `--persist` option adds the volume to the `VirtualMachine` resource. This keeps the disk attached after the VM
restarts. The `--serial` option sets the serial number of the disk. On the worker node, the disk appears at
`/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_linstor0`. Unlike the `/dev/sdX` name, this path does not change when the
kernel detects the disks in a different order.

## Configure the Storage Pool

After every worker node has a blank disk, create the storage pool with a `LinstorSatelliteConfiguration`. The following
example creates an LVM thin pool on the disk that you attached:

```yaml
apiVersion: piraeus.io/v1
kind: LinstorSatelliteConfiguration
metadata:
  name: storage-pool
spec:
  storagePools:
    - name: thinpool
      lvmThinPool:
        volumeGroup: linstor_thinpool
        thinPool: thinpool
      source:
        hostDevices:
          - /dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_linstor0
```

!!! warning

    Without a `nodeSelector`, the configuration applies to every node that runs a LINSTOR Satellite. The Piraeus
    Operator creates the LVM volume group on the device. Make sure that the device exists and is blank on every node
    that the configuration selects.

Verify the storage pools:

```
$ kubectl -n piraeus-datastore exec deploy/linstor-controller -- linstor storage-pool list
```

[Kubermatic Kubernetes Platform]: https://www.kubermatic.com/products/kubermatic-kubernetes-platform/
[machine-controller#2150]: https://github.com/kubermatic/machine-controller/issues/2150
