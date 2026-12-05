# Storage Pools on PersistentVolumeClaims

Piraeus Datastore can build LINSTOR® storage pools on `PersistentVolumeClaim` (PVC) block volumes using
[`source.persistentVolumeClaims`](../reference/linstorsatelliteconfiguration.md#specstoragepools). This lets LINSTOR
manage LVM or ZFS pools backed by another storage provider, such as cloud block disks, and replicate volumes across
nodes and availability zones with DRBD®.

## How the Holder DaemonSet Exposes Block Devices

For each claim template, the Operator creates one PVC per Satellite in the Operator namespace with `volumeMode: Block`,
and one holder DaemonSet named `linstor-satellite-pvc<separator><claim>`. The holder DaemonSet exists for two reasons:

* **Container runtime device mapping.** The `linstor-satellite` container bind-mounts the host `/dev` directory, and
  container runtimes do not create `volumeDevices` entries inside containers that mount host `/dev`. Instead, an
  unprivileged `initContainer` (`copy-pvc-device`) in the holder Pod receives the PVC as a raw block device and copies
  the device node to `/dev/piraeus-pvc/<claim>` on the host. The satellite, LVM, and ZFS read the device through their
  `/dev` mount.

* **Kernel usage across satellite restarts.** DRBD and LVM on the host continue using the backing block device while
  the `linstor-satellite` Pod restarts, for example during Operator upgrades. When the last Pod referencing a block
  volume on a node stops, the kubelet calls `NodeUnstageVolume` (which can log out of an iSCSI target) and the
  attach-detach controller can detach the volume while the kernel still uses it.

To prevent unexpected detaches, the holder DaemonSet is configured as follows:

* It uses `updateStrategy: OnDelete`, so updates do not restart running Pods until the Pod is deleted (for example,
  on a node reboot).
* It sets `priorityClassName: system-node-critical` and tolerates all taints (`operator: Exists`) so it stays scheduled
  wherever the Satellite runs.
* It uses a DaemonSet rather than a StatefulSet because node drains do not evict DaemonSet Pods.

!!! warning "Do not delete holder Pods while their storage pool is in use"

    Deleting a `linstor-satellite-pvc` Pod stops the only Pod referencing the PVC on that node, allowing Kubernetes to
    unstage or detach the backing device while DRBD or LVM is still active.

## Volume Binding Mode and Pending Claims

A `LinstorSatellite` is bound to a single Kubernetes Node and cannot reschedule onto another Node. Use a
`StorageClass` with `volumeBindingMode: WaitForFirstConsumer` so the scheduler binds each claim only after the holder
Pod is scheduled to that Satellite's Node:

* Zonal volumes (such as locally redundant cloud disks) are provisioned in the availability zone of that Node. With
  `volumeBindingMode: Immediate`, a zonal volume can be created in a zone that the Node cannot attach.
* Pre-provisioned local or zonal volumes are selected to match the Node.

If a claim cannot bind or attach yet, its storage pool waits without blocking the rest of the Satellite. The
`linstor-satellite` Pod keeps running, and the Satellite's `Configured` condition reports the missing device path under
`/dev/piraeus-pvc/`.

## Storage Provider Attachments and ZFS Imports

Prefer volumes presented directly by the hypervisor (such as Azure managed disks or Oracle Cloud `paravirtualized`
attachments). With in-guest iSCSI attachments (such as Oracle Cloud `iscsi`), re-establishing an iSCSI session after
a long network interruption can assign a new block device on the host. DRBD on that node can lose its backing device
until Pods restart.

When using `zfsPool` or `zfsThinPool`, the host must import the zpool before LINSTOR can use it. Operating systems
normally import zpools only at boot:

* If the volume attaches after the node boots (for example, over iSCSI), the pool remains unavailable until you import
  it manually inside the satellite container with `zpool import -f -d /dev/piraeus-pvc <zpool>`.
* Use `-f` only when no other node can access the volume at the same time.

## Empty-Volume Check

Before calling LINSTOR `CreateDevicePool`, the Operator probes every PVC device with `blkid -p`. LINSTOR invokes
`zpool create -f`, which would otherwise overwrite existing data such as an unimported zpool or a retained volume that
was bound again.

If `blkid` finds any signature on a claim device, the Operator refuses to create the pool and reports the detected
type and label in the Satellite's `Configured` condition. Existing `hostDevices` pools keep their previous behavior and
do not run this check.

## Online Pool Growth

Increasing `resources.requests.storage` in a PVC template expands the backing storage pool without restarting the
Satellite, provided the `StorageClass` sets `allowVolumeExpansion: true`:

1. After applying the Satellite resources, the Operator patches the PVC's requested storage to match the template. If
   the `StorageClass` rejects expansion, the error is reported in the `Applied` condition without blocking other
   resources. Decreases and any other edits to `source` are rejected by the validating webhook.
2. Once the PVC reports the increased `status.capacity` and `blockdev --getsize64` inside the satellite container sees
   the larger device, the Operator grows the backend:

    * **LVM (`lvmPool`, `lvmThinPool`)**: runs `pvresize` with a device filter restricted to `/dev/piraeus-pvc/`. Because
      the kubelet attaches a loop device for every mapped block volume, LVM sees each PV twice and refuses to resize a
      Volume Group with duplicate PVs. Including the whole `/dev/piraeus-pvc/` directory ensures multi-PV Volume Groups
      remain complete during the resize. For `lvmThinPool`, only the Volume Group grows; extend the thin pool and its
      metadata manually (for example with `lvextend`) because choosing metadata size requires operator input.
    * **ZFS (`zfsPool`, `zfsThinPool`)**: runs `zpool online -e` targeting the vdev's GUID (`blkid -p -o value -s
      UUID_SUB`). A zpool imported at boot may record a kernel path such as `/dev/vdc` instead of `/dev/piraeus-pvc/...`,
      which would make a literal path lookup fail.

3. After resizing a pool, the Operator annotates the claim with `piraeus.io/storage-pool-capacity` so resize commands do
   not re-run unnecessarily, and reconnects the Satellite in LINSTOR so LINSTOR refreshes the reported pool capacity.

## Claim Lifecycle, Deletion, and Node Replacement

Claims and holder DaemonSets have no Kubernetes `ownerReferences`. Deleting a `LinstorCluster` or `LinstorSatellite`
must not trigger Kubernetes garbage collection on pool data:

* **`Retain` (default)**: keeps claims and holder DaemonSets so LINSTOR retains the offline node and its pool data.
* **`Evacuate`**: deletes the claims and holder DaemonSets only after LINSTOR completes evacuation (moving replicas and
  snapshots off the node) and removes the node from LINSTOR.
* **`Delete`**: deletes the claims and holder DaemonSets only if the Kubernetes `Node` object no longer exists. If the
  `Node` still exists, the Operator keeps them because the node's kernel may still have the device open.
* **Removing a pool from `spec.storagePools`**: keeps the claims and holder DaemonSets; delete them manually once the
  data is no longer needed.

LINSTOR associates stored replicas with the node name, so a replacement node never reuses the claim of a deleted node.
Instead, the replacement node receives a new claim and LINSTOR restores replicas from the remaining nodes. When using
pre-provisioned volumes, ensure the storage provider cleans released volumes before offering them again; otherwise the
empty-volume check blocks reuse, or an existing Volume Group is registered as-is.
