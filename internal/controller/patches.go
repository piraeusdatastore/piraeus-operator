package controller

import (
	"encoding/json"
	"io/fs"
	"strings"

	cmmetav1 "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	corev1 "k8s.io/api/core/v1"
	kusttypes "sigs.k8s.io/kustomize/api/types"
	"sigs.k8s.io/kustomize/kyaml/resid"
	"sigs.k8s.io/yaml"

	piraeusiov1 "github.com/piraeusdatastore/piraeus-operator/v2/api/v1"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/resources/cluster"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/resources/satellite"
	"github.com/piraeusdatastore/piraeus-operator/v2/pkg/utils"
)

func ClusterLinstorPassphrasePatch(secretName string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/passphrase.yaml",
		map[string]any{
			"LINSTOR_PASSPHRASE_SECRET_NAME": secretName,
		},
	)
}

func ClusterLinstorInternalTLSPatch(secretName string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/internal-tls.yaml",
		map[string]any{
			"LINSTOR_INTERNAL_TLS_SECRET_NAME":   secretName,
			"LINSTOR_INTERNAL_TLS_CA_PROJECTION": caRef.ToVolumeProjection(secretName),
		},
	)
}

func ClusterLinstorInternalTLSCertManagerPatch(secretName string, issuer *cmmetav1.IssuerReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/internal-tls-cert-manager.yaml",
		map[string]any{
			"LINSTOR_INTERNAL_TLS_SECRET_NAME": secretName,
			"LINSTOR_INTERNAL_TLS_CERT_ISSUER": issuer,
		},
	)
}

func ClusterLinstorControllerNodeSelector(selector map[string]string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/linstor-controller-selector.yaml",
		map[string]any{
			"NODE_SELECTOR": selector,
		})
}

func ClusterLinstorControllerNodeAffinityPatch(affinity *corev1.NodeSelector) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/linstor-controller-node-affinity.yaml",
		map[string]any{
			"NODE_AFFINITY": affinity,
		})
}

func ClusterCSIControllerNodeSelector(selector map[string]string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/csi-controller-selector.yaml",
		map[string]any{
			"NODE_SELECTOR": selector,
		})
}

func ClusterCSIControllerNodeAffinityPatch(affinity *corev1.NodeSelector) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/csi-controller-node-affinity.yaml",
		map[string]any{
			"NODE_AFFINITY": affinity,
		})
}

func ClusterAffinityControllerNodeSelector(selector map[string]string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/affinity-controller-selector.yaml",
		map[string]any{
			"NODE_SELECTOR": selector,
		})
}

func ClusterAffinityControllerNodeAffinityPatch(affinity *corev1.NodeSelector) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/affinity-controller-node-affinity.yaml",
		map[string]any{
			"NODE_AFFINITY": affinity,
		})
}

func ClusterCSINodeSelectorPatch(selector map[string]string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/csi-node-selector.yaml",
		map[string]any{
			"NODE_SELECTOR": selector,
		})
}

func ClusterCSINodeNodeAffinityPatch(affinity *corev1.NodeSelector) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/csi-node-node-affinity.yaml",
		map[string]any{
			"NODE_AFFINITY": affinity,
		})
}

func ClusterHAControllerNodeSelectorPatch(selector map[string]string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/ha-controller-node-selector.yaml",
		map[string]any{
			"NODE_SELECTOR": selector,
		})
}

func ClusterHAControllerNodeAffinityPatch(affinity *corev1.NodeSelector) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/ha-controller-node-affinity.yaml",
		map[string]any{
			"NODE_AFFINITY": affinity,
		})
}

func ClusterNFSServerNodeSelectorPatch(selector map[string]string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/nfs-server-node-selector.yaml",
		map[string]any{
			"NODE_SELECTOR": selector,
		})
}

func ClusterNFSServerNodeAffinityPatch(affinity *corev1.NodeSelector) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/nfs-server-node-affinity.yaml",
		map[string]any{
			"NODE_AFFINITY": affinity,
		})
}

func ClusterApiTLSPatch(apiSecretName, clientSecretName string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls.yaml",
		map[string]any{
			"LINSTOR_API_TLS_SECRET_NAME":          apiSecretName,
			"LINSTOR_API_TLS_CA_PROJECTION":        caRef.ToVolumeProjection(apiSecretName),
			"LINSTOR_API_TLS_CLIENT_SECRET_NAME":   clientSecretName,
			"LINSTOR_API_TLS_CLIENT_CA_PROJECTION": caRef.ToVolumeProjection(clientSecretName),
		})
}

func ClusterControllerCertRotationPatch() ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/controller-cert-rotation.yaml",
		nil,
	)
}

func ClusterApiTLSCertManagerPatch(secretName string, issuer *cmmetav1.IssuerReference, dnsNames []string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls-cert-manager.yaml",
		map[string]any{
			"LINSTOR_API_TLS_SECRET_NAME": secretName,
			"LINSTOR_API_TLS_CERT_ISSUER": issuer,
			"LINSTOR_API_TLS_DNS_NAMES":   dnsNames,
		})
}

func ClusterApiEndpointPatch(url string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-endpoint.yaml",
		map[string]any{
			"LINSTOR_CONTROLLER_URL": url,
		})
}

func ClusterCSIControllerDisableRWXPatch() ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/csi-controller-disable-rwx.yaml",
		nil,
	)
}

func ClusterCSIControllerDisableVolumeGroupSnapshotPatch() ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/csi-controller-disable-volume-group-snapshots.yaml",
		nil,
	)
}

func ClusterCSIControllerApiTLSPatch(controllerSecret string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls-csi-controller.yaml",
		map[string]any{
			"LINSTOR_CSI_CONTROLLER_API_TLS_SECRET_NAME": controllerSecret,
			"LINSTOR_CSI_CONTROLLER_API_TLS_CA_SOURCE":   caRef.ToEnvVarSource(controllerSecret),
		})
}

func ClusterAffinityControllerApiTLSPatch(controllerSecret string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls-affinity-controller.yaml",
		map[string]any{
			"LINSTOR_AFFINITY_CONTROLLER_API_TLS_SECRET_NAME": controllerSecret,
			"LINSTOR_AFFINITY_CONTROLLER_API_TLS_CA_SOURCE":   caRef.ToEnvVarSource(controllerSecret),
		})
}

func ClusterCSINodeApiTLSPatch(nodeSecret string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls-csi-node.yaml",
		map[string]any{
			"LINSTOR_CSI_NODE_API_TLS_SECRET_NAME": nodeSecret,
			"LINSTOR_CSI_NODE_API_TLS_CA_SOURCE":   caRef.ToEnvVarSource(nodeSecret),
		})
}

func ClusterNFSServerApiTLSPatch(serverSecret string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls-nfs-server.yaml",
		map[string]any{
			"LINSTOR_CSI_NFS_SERVER_API_TLS_SECRET_NAME": serverSecret,
			"LINSTOR_CSI_NFS_SERVER_API_TLS_CA_SOURCE":   caRef.ToEnvVarSource(serverSecret),
		})
}

func ClusterApiTLSClientCertManagerPatch(certName, secretName string, issuer *cmmetav1.IssuerReference) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/api-tls-client-cert-manager.yaml",
		map[string]any{
			"CERTIFICATE_NAME":                   certName,
			"LINSTOR_API_TLS_CLIENT_SECRET_NAME": secretName,
			"LINSTOR_API_TLS_CLIENT_CERT_ISSUER": issuer,
		})
}

func PullSecretPatch(secretName string) ([]kusttypes.Patch, error) {
	return render(
		cluster.Resources,
		"patches/pull-secret.yaml",
		map[string]any{
			"IMAGE_PULL_SECRET": secretName,
		})
}

func SatelliteLinstorInternalTLSPatch(secretName string, caRef *piraeusiov1.CAReference) ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/internal-tls.yaml",
		map[string]any{
			"LINSTOR_INTERNAL_TLS_SECRET_NAME":   secretName,
			"LINSTOR_INTERNAL_TLS_CA_PROJECTION": caRef.ToVolumeProjection(secretName),
		},
	)
}

func SatelliteLinstorInternalTLSCertManagerPatch(secretName string, issuer *cmmetav1.IssuerReference) ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/internal-tls-cert-manager.yaml",
		map[string]any{
			"LINSTOR_INTERNAL_TLS_SECRET_NAME": secretName,
			"LINSTOR_INTERNAL_TLS_CERT_ISSUER": issuer,
		},
	)
}

func SatelliteLinstorHandshakeDaemonPatch() ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/tlshd.yaml",
		nil,
	)
}

func SatelliteCommonNodePatch(nodeName string) ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/common-node.yaml",
		map[string]any{
			"NODE_NAME": nodeName,
		},
	)
}

func SatellitePrecompiledModulePatch() ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/precompiled-module.yaml",
		nil,
	)
}

// SatelliteLvmlockdPatch mounts the host's lvmlockd pid file into the satellite container.
// The lvmlockd sockets are covered by the /run/lvm mount in the base resources, which LVM
// always requires. The pid file lives directly in /run; it is patched in separately so we
// don't have to expose the host's entire /run tmpfs just for this one optional file.
func SatelliteLvmlockdPatch() ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/lvmlockd.yaml",
		nil,
	)
}

func SatelliteHostPathVolumePatch(volumeName, hostPath string) ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/host-path-volume.yaml",
		map[string]any{
			"VOLUME_NAME": volumeName,
			"HOST_PATH":   hostPath,
		},
	)
}

func SatelliteHostPathVolumeEnvPatch(hostPaths []string) ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/host-path-volume-env.yaml",
		map[string]any{
			"HOST_PATHS": strings.Join(hostPaths, ":"),
		},
	)
}

// SatellitePersistentVolumeClaimDevicePatch configures the holder DaemonSet of the PersistentVolumeClaim: it runs on
// the node, attaches the claim as raw block device and copies the device node to the host directory pvcDeviceDir.
func SatellitePersistentVolumeClaimDevicePatch(nodeName, claimName string) ([]kusttypes.Patch, error) {
	return render(
		satellite.Resources,
		"patches/pvc-device.yaml",
		map[string]any{
			"NODE_NAME":  nodeName,
			"CLAIM_NAME": claimName,
			// The copy script in the patch copies all devices from /pvc.
			"DEVICE_PATH": "/pvc/" + claimName,
			"DEVICE_DIR":  pvcDeviceDir,
		},
	)
}

func TolerationsPatch(kind, name string, tolerations []corev1.Toleration) ([]kusttypes.Patch, error) {
	patches, err := render(
		cluster.Resources,
		"patches/tolerations.yaml",
		map[string]any{
			"KIND":        kind,
			"NAME":        name,
			"TOLERATIONS": tolerations,
		})
	if err != nil {
		return nil, err
	}

	for i := range patches {
		patches[i].Target = &kusttypes.Selector{
			ResId: resid.NewResIdKindOnly(kind, name),
		}
	}

	return patches, nil
}

func ComponentPodTemplate(kind, name string, template json.RawMessage) ([]kusttypes.Patch, error) {
	patches, err := render(
		cluster.Resources,
		"patches/pod-template.yaml",
		map[string]any{
			"KIND":     kind,
			"NAME":     name,
			"TEMPLATE": template,
		},
	)
	if err != nil {
		return nil, err
	}

	for i := range patches {
		patches[i].Target = &kusttypes.Selector{
			ResId: resid.NewResIdKindOnly(kind, name),
		}
	}

	return patches, nil
}

func ComponentDeploymentReplicasPatch(kind, name string, spec *piraeusiov1.DeploymentComponentSpec) ([]kusttypes.Patch, error) {
	replicas := spec.GetReplicas()
	if replicas == nil {
		return nil, nil
	}

	return ComponentReplicasPatch(kind, name, *replicas)
}

func ComponentReplicasPatch(kind, name string, replicas int32) ([]kusttypes.Patch, error) {
	patches, err := render(
		cluster.Resources,
		"patches/replicas-patch.yaml",
		map[string]any{
			"KIND":     kind,
			"NAME":     name,
			"REPLICAS": replicas,
		},
	)
	if err != nil {
		return nil, err
	}

	for i := range patches {
		patches[i].Target = &kusttypes.Selector{
			ResId: resid.NewResIdKindOnly(kind, name),
		}
	}

	return patches, nil
}

func render(f fs.FS, fileName string, params map[string]any) ([]kusttypes.Patch, error) {
	raw, err := fs.ReadFile(f, fileName)
	if err != nil {
		return nil, err
	}

	var patches []kusttypes.Patch
	err = yaml.Unmarshal(raw, &patches)
	if err != nil {
		return nil, err
	}

	return utils.RenderPatches(params, patches...)
}
