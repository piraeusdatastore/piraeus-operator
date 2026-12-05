package v1

import (
	"fmt"
	"path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	lclient "github.com/LINBIT/golinstor/client"
	"golang.org/x/exp/slices"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

type LinstorStoragePool struct {
	// Name of the storage pool in linstor.
	//+kubebuilder:validation:MinLength=3
	Name string `json:"name"`

	// Properties to set on the storage pool.
	// +listType=map
	// +listMapKey=name
	// +patchMergeKey=name
	// +patchStrategy=merge
	Properties []LinstorNodeProperty `json:"properties,omitempty"`

	// Configures a LVM Volume Group as storage pool.
	// +kubebuilder:validation:Optional
	LvmPool *LinstorStoragePoolLvm `json:"lvmPool,omitempty"`
	// Configures a LVM Thin Pool as storage pool.
	// +kubebuilder:validation:Optional
	LvmThinPool *LinstorStoragePoolLvmThin `json:"lvmThinPool,omitempty"`
	// Configures a file system based storage pool, allocating a regular file per volume.
	// +kubebuilder:validation:Optional
	FilePool *LinstorStoragePoolFile `json:"filePool,omitempty"`
	// Configures a file system based storage pool, allocating a sparse file per volume.
	// +kubebuilder:validation:Optional
	FileThinPool *LinstorStoragePoolFile `json:"fileThinPool,omitempty"`
	// Configures a ZFS system based storage pool, allocating zvols from the given zpool.
	// +kubebuilder:validation:Optional
	ZfsPool *LinstorStoragePoolZfs `json:"zfsPool,omitempty"`
	// Configures a ZFS system based storage pool, allocating sparse zvols from the given zpool.
	// +kubebuilder:validation:Optional
	ZfsThinPool *LinstorStoragePoolZfs `json:"zfsThinPool,omitempty"`

	Source *LinstorStoragePoolSource `json:"source,omitempty"`
}

func (p *LinstorStoragePool) ProviderKind() lclient.ProviderKind {
	switch {
	case p.LvmPool != nil:
		return lclient.LVM
	case p.LvmThinPool != nil:
		return lclient.LVM_THIN
	case p.FilePool != nil:
		return lclient.FILE
	case p.FileThinPool != nil:
		return lclient.FILE_THIN
	case p.ZfsPool != nil:
		return lclient.ZFS
	case p.ZfsThinPool != nil:
		return lclient.ZFS_THIN
	}

	return ""
}

func (p *LinstorStoragePool) PoolName() string {
	switch {
	case p.LvmPool != nil:
		if p.LvmPool.VolumeGroup != "" {
			return p.LvmPool.VolumeGroup
		}

		return p.Name
	case p.LvmThinPool != nil:
		lvName := p.LvmThinPool.ThinPool
		if lvName == "" {
			lvName = p.Name
		}

		vgName := p.LvmThinPool.VolumeGroup
		if vgName == "" {
			vgName = fmt.Sprintf("linstor_%s", lvName)
		}

		return fmt.Sprintf("%s/%s", vgName, lvName)
	case p.FilePool != nil:
		return p.FilePool.DirectoryOrDefault(p.Name)
	case p.FileThinPool != nil:
		return p.FileThinPool.DirectoryOrDefault(p.Name)
	case p.ZfsPool != nil:
		if p.ZfsPool.ZPool == "" {
			return p.Name
		}
		return p.ZfsPool.ZPool
	case p.ZfsThinPool != nil:
		if p.ZfsThinPool.ZPool == "" {
			return p.Name
		}
		return p.ZfsThinPool.ZPool
	}
	return ""
}

func (p *LinstorStoragePool) PvCreateArguments() []string {
	switch {
	case p.LvmPool != nil:
		return p.LvmPool.PhysicalVolumeCreateArguments
	case p.LvmThinPool != nil:
		return p.LvmThinPool.PhysicalVolumeCreateArguments
	default:
		return nil
	}
}

func (p *LinstorStoragePool) VgCreateArguments() []string {
	switch {
	case p.LvmPool != nil:
		return p.LvmPool.VolumeGroupCreateArguments
	case p.LvmThinPool != nil:
		return p.LvmThinPool.VolumeGroupCreateArguments
	default:
		return nil
	}
}

// SharedSpace returns the name of the shared space this storage pool belongs to, if any.
func (p *LinstorStoragePool) SharedSpace() string {
	if p.LvmPool != nil {
		return p.LvmPool.SharedSpace
	}

	return ""
}

// ExternalLocking reports whether locking of the shared backing storage is managed outside of LINSTOR.
func (p *LinstorStoragePool) ExternalLocking() bool {
	return p.LvmPool != nil && p.LvmPool.ExternalLocking
}

func (p *LinstorStoragePool) LvCreateArguments() []string {
	switch {
	case p.LvmThinPool != nil:
		return p.LvmThinPool.LogicalVolumeCreateArguments
	default:
		return nil
	}
}

// BackendProbeCommand returns a read-only command that lists the existing backend storage objects of the same
// kind as this storage pool (all LVM volume groups, or all ZFS datasets), one identifier per line. It returns
// nil for storage pools without a separate backend to probe (file based pools).
func (p *LinstorStoragePool) BackendProbeCommand() []string {
	switch {
	case p.LvmPool != nil:
		return []string{"vgs", "--noheadings", "--options", "vg_name"}
	case p.LvmThinPool != nil:
		// Output "<vg>/<lv>" to match the identifier returned by PoolName for thin pools.
		return []string{"lvs", "--noheadings", "--separator", "/", "--options", "vg_name,lv_name"}
	case p.ZfsPool != nil, p.ZfsThinPool != nil:
		return []string{"zfs", "list", "-H", "-o", "name"}
	default:
		return nil
	}
}

func (p *LinstorStoragePool) ZpoolCreateArguments() []string {
	switch {
	case p.ZfsPool != nil:
		if len(p.ZfsPool.ZpoolCreateArguments) == 0 {
			return []string{"-o", "failmode=continue"}
		}

		return p.ZfsPool.ZpoolCreateArguments
	case p.ZfsThinPool != nil:
		if len(p.ZfsThinPool.ZpoolCreateArguments) == 0 {
			return []string{"-o", "failmode=continue"}
		}

		return p.ZfsThinPool.ZpoolCreateArguments
	default:
		return nil
	}
}

type LinstorStoragePoolLvm struct {
	// VolumeGroup is the name of the Volume Group (VG) to use.
	VolumeGroup string `json:"volumeGroup,omitempty"`

	// PhysicalVolumeCreateArguments are arguments to pass to "pvcreate".
	// This has no effect on an existing VG, it only applies when the VG initially gets created.
	// +kubebuilder:validation:Optional
	PhysicalVolumeCreateArguments []string `json:"physicalVolumeCreateArguments,omitempty"`

	// VolumeGroupCreateArguments are arguments to pass to "vgcreate".
	// This has no effect on an existing VG, it only applies when the VG initially gets created.
	// +kubebuilder:validation:Optional
	VolumeGroupCreateArguments []string `json:"volumeGroupCreateArguments,omitempty"`

	// SharedSpace marks the VG as shared between multiple nodes, identified by the given name.
	// All storage pools backed by the same physical storage must use the same shared space name.
	// A shared VG must be set up manually on the hosts, it cannot be created from source devices.
	// +kubebuilder:validation:Optional
	SharedSpace string `json:"sharedSpace,omitempty"`

	// ExternalLocking skips LINSTOR's internal locking for the shared VG, relying on an external
	// lock manager such as lvmlockd on the hosts instead.
	// +kubebuilder:validation:Optional
	ExternalLocking bool `json:"externalLocking,omitempty"`
}

type LinstorStoragePoolLvmThin struct {
	VolumeGroup string `json:"volumeGroup,omitempty"`
	// ThinPool is the name of the thinpool LV (without VG prefix).
	ThinPool string `json:"thinPool,omitempty"`

	// PhysicalVolumeCreateArguments are arguments to pass to "pvcreate".
	// This has no effect on an existing VG, it only applies when the VG initially gets created.
	// +kubebuilder:validation:Optional
	PhysicalVolumeCreateArguments []string `json:"physicalVolumeCreateArguments,omitempty"`

	// VolumeGroupCreateArguments are arguments to pass to "vgcreate".
	// This has no effect on an existing VG, it only applies when the VG initially gets created.
	// +kubebuilder:validation:Optional
	VolumeGroupCreateArguments []string `json:"volumeGroupCreateArguments,omitempty"`

	// LogicalVolumeCreateArguments are arguments to pass to "lvcreate".
	// This has no effect on an existing thinpool, it only applies when the thinpool initially gets created.
	// +kubebuilder:validation:Optional
	LogicalVolumeCreateArguments []string `json:"logicalVolumeCreateArguments,omitempty"`
}

type LinstorStoragePoolFile struct {
	// Directory is the path to the host directory used to store volume data.
	Directory string `json:"directory,omitempty"`
}

type LinstorStoragePoolZfs struct {
	// ZPool is the name of the ZFS zpool.
	ZPool string `json:"zPool,omitempty"`

	// ZpoolCreateArguments are arguments to pass to "zpool create".
	// This has no effect on an existing zpool, it only applies when the zpool initially gets created.
	//
	// If not set, "-o failmode=continue" is automatically added to ensure a failed zpool does not stop replication
	// to and from other nodes in the cluster.
	//
	// +kubebuilder:validation:Optional
	ZpoolCreateArguments []string `json:"zpoolCreateArguments,omitempty"`
}

type LinstorStoragePoolSource struct {
	// HostDevices is a list of device paths used to configure the given pool.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MinItems:=1
	HostDevices []string `json:"hostDevices,omitempty"`

	// PersistentVolumeClaims is a list of templates for PersistentVolumeClaims used to configure the given pool.
	// For every template, the Operator creates one PersistentVolumeClaim per Satellite and attaches it as raw block
	// device. The Operator deletes these PersistentVolumeClaims only after it removed the Satellite from LINSTOR, and
	// no node can use them any more: after evacuation, or with the "Delete" deletion policy after the node is gone.
	// +kubebuilder:validation:Optional
	// +kubebuilder:validation:MinItems:=1
	PersistentVolumeClaims []LinstorStoragePoolPersistentVolumeClaim `json:"persistentVolumeClaims,omitempty"`
}

type LinstorStoragePoolPersistentVolumeClaim struct {
	Metadata LinstorStoragePoolPersistentVolumeClaimMetadata `json:"metadata"`

	// Spec of the PersistentVolumeClaim. The volume mode is always "Block".
	Spec corev1.PersistentVolumeClaimSpec `json:"spec"`
}

type LinstorStoragePoolPersistentVolumeClaimMetadata struct {
	// Name of the template. The PersistentVolumeClaim of a Satellite uses the name with the Satellite name as suffix.
	Name string `json:"name"`
}

func (l *LinstorStoragePoolFile) DirectoryOrDefault(name string) string {
	if l.Directory == "" {
		return filepath.Join("/var/lib/linstor-pools", name)
	}

	return l.Directory
}

func (l *LinstorStoragePoolZfs) Validate(oldSP *LinstorStoragePool, fieldPrefix *field.Path, name string, thin bool) (admission.Warnings, field.ErrorList) {
	var result field.ErrorList
	var warnings admission.Warnings

	if oldSP != nil {
		if thin && oldSP.ZfsThinPool == nil {
			result = append(result, field.Forbidden(fieldPrefix, "Cannot change storage pool type"))
		} else if !thin && oldSP.ZfsPool == nil {
			result = append(result, field.Forbidden(fieldPrefix, "Cannot change storage pool type"))
		}
	}

	//nolint:govet // cannot deal with type inference on slices.Equal
	if oldSP != nil && thin && oldSP.ZfsThinPool != nil && !slices.Equal(l.ZpoolCreateArguments, oldSP.ZfsThinPool.ZpoolCreateArguments) {
		warnings = append(warnings, fmt.Sprintf("%s: Update will only apply to new nodes", fieldPrefix.Child("zpoolCreateArguments")))
	}

	//nolint:govet // cannot deal with type inference on slices.Equal
	if oldSP != nil && !thin && oldSP.ZfsPool != nil && !slices.Equal(l.ZpoolCreateArguments, oldSP.ZfsPool.ZpoolCreateArguments) {
		warnings = append(warnings, fmt.Sprintf("%s: Update will only apply to new nodes", fieldPrefix.Child("zpoolCreateArguments")))
	}

	return warnings, result
}

func (s *LinstorStoragePoolSource) Validate(oldSP *LinstorStoragePool, knownDevices sets.Set[string], fieldPrefix *field.Path) field.ErrorList {
	if s == nil {
		return nil
	}

	if oldSP != nil {
		if !reflect.DeepEqual(s, oldSP.Source) {
			return field.ErrorList{
				field.Forbidden(fieldPrefix, "Cannot change source"),
			}
		}
	}

	var result field.ErrorList

	if s.HostDevices != nil && s.PersistentVolumeClaims != nil {
		result = append(result, field.Forbidden(
			fieldPrefix,
			"Must specify exactly 1 type of storage pool source",
		))
	}

	for j := range s.PersistentVolumeClaims {
		pvcPrefix := fieldPrefix.Child("persistentVolumeClaims", strconv.Itoa(j))
		name := s.PersistentVolumeClaims[j].Metadata.Name

		for _, msg := range validation.IsDNS1123Label(name) {
			result = append(result, field.Invalid(pvcPrefix.Child("metadata", "name"), name, msg))
		}

		// Template names share the set with device paths: a valid name never starts with "/", so they cannot collide.
		if knownDevices.Has(name) {
			result = append(result, field.Duplicate(pvcPrefix.Child("metadata", "name"), name))
		}

		knownDevices.Insert(name)

		if mode := s.PersistentVolumeClaims[j].Spec.VolumeMode; mode != nil && *mode != corev1.PersistentVolumeBlock {
			result = append(result, field.NotSupported(pvcPrefix.Child("spec", "volumeMode"), *mode, []corev1.PersistentVolumeMode{corev1.PersistentVolumeBlock}))
		}
	}

	if s.HostDevices != nil {
		for j, src := range s.HostDevices {
			if !strings.HasPrefix(src, "/dev/") {
				result = append(result, field.Invalid(
					fieldPrefix.Child("hostDevices", strconv.Itoa(j)),
					src,
					"Path not rooted in /dev",
				))
			}

			if path.Clean(src) != src {
				result = append(result, field.Invalid(
					fieldPrefix.Child("hostDevices", strconv.Itoa(j)),
					src,
					"Not an absolute device path",
				))
			}

			if knownDevices.Has(src) {
				result = append(result, field.Duplicate(
					fieldPrefix.Child("hostDevices", strconv.Itoa(j)),
					src,
				))
			}

			knownDevices.Insert(src)
		}
	} else if s.PersistentVolumeClaims == nil {
		result = append(result, field.Required(
			fieldPrefix,
			"Must specify exactly 1 type of storage pool source",
		))
	}

	return result
}
