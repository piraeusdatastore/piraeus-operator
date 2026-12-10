package v1_test

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation/field"

	piraeusiov1 "github.com/piraeusdatastore/piraeus-operator/v2/api/v1"
)

func TestLinstorStoragePool_BackendProbeCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		pool piraeusiov1.LinstorStoragePool
		want []string
	}{
		{
			name: "lvm",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1", LvmPool: &piraeusiov1.LinstorStoragePoolLvm{VolumeGroup: "vg1"}},
			want: []string{"vgs", "--noheadings", "--options", "vg_name"},
		},
		{
			name: "lvm-thin",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1", LvmThinPool: &piraeusiov1.LinstorStoragePoolLvmThin{VolumeGroup: "vg1", ThinPool: "thin1"}},
			want: []string{"lvs", "--noheadings", "--separator", "/", "--options", "vg_name,lv_name"},
		},
		{
			name: "zfs",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1", ZfsPool: &piraeusiov1.LinstorStoragePoolZfs{ZPool: "tank"}},
			want: []string{"zfs", "list", "-H", "-o", "name"},
		},
		{
			name: "zfs-thin",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1", ZfsThinPool: &piraeusiov1.LinstorStoragePoolZfs{ZPool: "tank"}},
			want: []string{"zfs", "list", "-H", "-o", "name"},
		},
		{
			name: "file",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1", FilePool: &piraeusiov1.LinstorStoragePoolFile{}},
			want: nil,
		},
		{
			name: "file-thin",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1", FileThinPool: &piraeusiov1.LinstorStoragePoolFile{}},
			want: nil,
		},
		{
			name: "empty",
			pool: piraeusiov1.LinstorStoragePool{Name: "pool1"},
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := tt.pool.BackendProbeCommand()
			if !slices.Equal(got, tt.want) {
				t.Errorf("BackendProbeCommand() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLinstorStoragePoolSource_Validate(t *testing.T) {
	t.Parallel()

	claim := func(name string, mode corev1.PersistentVolumeMode) piraeusiov1.LinstorStoragePoolPersistentVolumeClaim {
		result := piraeusiov1.LinstorStoragePoolPersistentVolumeClaim{
			Metadata: piraeusiov1.LinstorStoragePoolPersistentVolumeClaimMetadata{Name: name},
		}
		if mode != "" {
			result.Spec.VolumeMode = &mode
		}
		return result
	}

	tests := []struct {
		name   string
		source piraeusiov1.LinstorStoragePoolSource
		want   []string
	}{
		{
			name:   "host devices",
			source: piraeusiov1.LinstorStoragePoolSource{HostDevices: []string{"/dev/sdb"}},
		},
		{
			name: "claims",
			source: piraeusiov1.LinstorStoragePoolSource{PersistentVolumeClaims: []piraeusiov1.LinstorStoragePoolPersistentVolumeClaim{
				claim("disk1", ""), claim("disk2", corev1.PersistentVolumeBlock),
			}},
		},
		{
			name: "no source",
			want: []string{"spec.source"},
		},
		{
			name: "host devices and claims",
			source: piraeusiov1.LinstorStoragePoolSource{
				HostDevices:            []string{"/dev/sdb"},
				PersistentVolumeClaims: []piraeusiov1.LinstorStoragePoolPersistentVolumeClaim{claim("disk1", "")},
			},
			want: []string{"spec.source"},
		},
		{
			name: "invalid and duplicate claim names, filesystem mode",
			source: piraeusiov1.LinstorStoragePoolSource{PersistentVolumeClaims: []piraeusiov1.LinstorStoragePoolPersistentVolumeClaim{
				claim("Disk_1", ""), claim("disk", ""), claim("disk", ""), claim("fs", corev1.PersistentVolumeFilesystem),
			}},
			want: []string{
				"spec.source.persistentVolumeClaims.0.metadata.name",
				"spec.source.persistentVolumeClaims.2.metadata.name",
				"spec.source.persistentVolumeClaims.3.spec.volumeMode",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			errs := tt.source.Validate(nil, sets.New[string](), field.NewPath("spec", "source"))

			var got []string
			for _, err := range errs {
				got = append(got, err.Field)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("Validate() error fields = %v, want %v (errors: %v)", got, tt.want, errs)
			}
		})
	}
}

func TestLinstorStoragePoolSource_ValidateUpdate(t *testing.T) {
	t.Parallel()

	source := func(size, storageClass string) *piraeusiov1.LinstorStoragePoolSource {
		return &piraeusiov1.LinstorStoragePoolSource{PersistentVolumeClaims: []piraeusiov1.LinstorStoragePoolPersistentVolumeClaim{{
			Metadata: piraeusiov1.LinstorStoragePoolPersistentVolumeClaimMetadata{Name: "disk"},
			Spec: corev1.PersistentVolumeClaimSpec{
				StorageClassName: &storageClass,
				Resources:        corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse(size)}},
			},
		}}}
	}
	old := &piraeusiov1.LinstorStoragePool{Name: "pool1", LvmPool: &piraeusiov1.LinstorStoragePoolLvm{}, Source: source("10Gi", "sc")}

	tests := []struct {
		name   string
		source *piraeusiov1.LinstorStoragePoolSource
		want   []string
	}{
		{name: "unchanged", source: source("10Gi", "sc")},
		{name: "increase storage", source: source("20Gi", "sc")},
		{name: "decrease storage", source: source("5Gi", "sc"), want: []string{"spec.source.persistentVolumeClaims.0.spec.resources.requests.storage"}},
		{name: "change storage class", source: source("10Gi", "other"), want: []string{"spec.source"}},
		{name: "replace claims with host devices", source: &piraeusiov1.LinstorStoragePoolSource{HostDevices: []string{"/dev/sdb"}}, want: []string{"spec.source"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, err := range tt.source.Validate(old, sets.New[string](), field.NewPath("spec", "source")) {
				got = append(got, err.Field)
			}

			if !slices.Equal(got, tt.want) {
				t.Errorf("Validate() error fields = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLinstorStoragePool_BackendGrowCommand(t *testing.T) {
	t.Parallel()

	const device = "/dev/piraeus-pvc/disk.node1"
	lvm := []string{"pvresize", "--config", `devices { filter = [ "a|^/dev/piraeus-pvc/|", "r|.*|" ] }`, device}
	zfs := func(zpool string) []string {
		return []string{"sh", "-c", `zpool online -e "$1" "$(blkid -p -o value -s UUID_SUB "$2")"`, "sh", zpool, device}
	}

	tests := []struct {
		name string
		pool piraeusiov1.LinstorStoragePool
		want []string
	}{
		{name: "lvm", pool: piraeusiov1.LinstorStoragePool{Name: "pool1", LvmPool: &piraeusiov1.LinstorStoragePoolLvm{}}, want: lvm},
		{name: "lvm-thin", pool: piraeusiov1.LinstorStoragePool{Name: "pool1", LvmThinPool: &piraeusiov1.LinstorStoragePoolLvmThin{}}, want: lvm},
		{name: "zfs", pool: piraeusiov1.LinstorStoragePool{Name: "pool1", ZfsPool: &piraeusiov1.LinstorStoragePoolZfs{ZPool: "tank"}}, want: zfs("tank")},
		{name: "zfs-thin", pool: piraeusiov1.LinstorStoragePool{Name: "pool1", ZfsThinPool: &piraeusiov1.LinstorStoragePoolZfs{}}, want: zfs("pool1")},
		{name: "file", pool: piraeusiov1.LinstorStoragePool{Name: "pool1", FilePool: &piraeusiov1.LinstorStoragePoolFile{}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.pool.BackendGrowCommand(device); !slices.Equal(got, tt.want) {
				t.Errorf("BackendGrowCommand() = %v, want %v", got, tt.want)
			}
		})
	}
}
