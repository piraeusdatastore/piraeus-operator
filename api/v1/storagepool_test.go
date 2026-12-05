package v1_test

import (
	"slices"
	"testing"

	corev1 "k8s.io/api/core/v1"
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
