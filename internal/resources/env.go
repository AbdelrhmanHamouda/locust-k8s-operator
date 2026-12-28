/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package resources

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/config"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

// secretVolumeHashLength is the number of hex characters of the Secret name's hash
// used in volume names that cannot carry the name as it is.
const secretVolumeHashLength = 10

// buildEnvFrom creates EnvFromSource entries from ConfigMap and Secret refs.
// Returns envFrom slice for container spec.
func buildEnvFrom(lt *locustv2.LocustTest) []corev1.EnvFromSource {
	if lt.Spec.Env == nil {
		return nil
	}

	if len(lt.Spec.Env.ConfigMapRefs) == 0 && len(lt.Spec.Env.SecretRefs) == 0 {
		return nil
	}

	envFrom := make([]corev1.EnvFromSource, 0, len(lt.Spec.Env.ConfigMapRefs)+len(lt.Spec.Env.SecretRefs))

	// Process ConfigMapRefs
	for _, cmRef := range lt.Spec.Env.ConfigMapRefs {
		envFrom = append(envFrom, corev1.EnvFromSource{
			Prefix: cmRef.Prefix,
			ConfigMapRef: &corev1.ConfigMapEnvSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: cmRef.Name,
				},
			},
		})
	}

	// Process SecretRefs
	for _, secretRef := range lt.Spec.Env.SecretRefs {
		envFrom = append(envFrom, corev1.EnvFromSource{
			Prefix: secretRef.Prefix,
			SecretRef: &corev1.SecretEnvSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: secretRef.Name,
				},
			},
		})
	}

	return envFrom
}

// buildKafkaEnvVars creates the Kafka environment variables for the Locust container.
func buildKafkaEnvVars(cfg *config.OperatorConfig) []corev1.EnvVar {
	envVars := []corev1.EnvVar{
		{Name: envKafkaBootstrapServers, Value: cfg.KafkaBootstrapServers},
		{Name: envKafkaSecurityEnabled, Value: strconv.FormatBool(cfg.KafkaSecurityEnabled)},
		{Name: envKafkaSecurityProtocol, Value: cfg.KafkaSecurityProtocol},
		{Name: envKafkaSaslMechanism, Value: cfg.KafkaSaslMechanism},
		{Name: envKafkaSaslJaasConfig, Value: cfg.KafkaSaslJaasConfig},
	}
	if cfg.KafkaCredentialsSecret == "" {
		return append(envVars,
			corev1.EnvVar{Name: envKafkaUsername, Value: cfg.KafkaUsername},
			corev1.EnvVar{Name: envKafkaPassword, Value: cfg.KafkaPassword},
		)
	}
	return append(envVars,
		secretKeyEnvVar(envKafkaUsername, cfg.KafkaCredentialsSecret, cfg.KafkaUsernameKey),
		secretKeyEnvVar(envKafkaPassword, cfg.KafkaCredentialsSecret, cfg.KafkaPasswordKey),
	)
}

// secretKeyEnvVar creates an environment variable that refers to a key of a Secret
// in the namespace of the pod.
func secretKeyEnvVar(name, secretName, key string) corev1.EnvVar {
	return corev1.EnvVar{
		Name: name,
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: secretName},
				Key:                  key,
			},
		},
	}
}

// buildEnvVars combines Kafka env vars, OTel env vars, PYTHONPATH, and user-defined
// env vars.
func buildEnvVars(lt *locustv2.LocustTest, cfg *config.OperatorConfig) []corev1.EnvVar {
	testVars := buildOTelEnvVars(lt)
	var ownVars []corev1.EnvVar
	if lt.Spec.Env != nil {
		ownVars = lt.Spec.Env.Variables
	}
	if files := lt.Spec.TestFiles; files != nil && files.LibConfigMapRef != "" &&
		!slices.ContainsFunc(ownVars, func(v corev1.EnvVar) bool { return v.Name == envPythonPath }) {
		// Lets the test script import the library files
		_, libPath := files.MountPaths()
		testVars = append(testVars, corev1.EnvVar{Name: envPythonPath, Value: libPath})
	}
	testVars = append(testVars, ownVars...)

	// The kubelet resolves every reference, also one that a later variable overrides.
	// Without its Secret the container would not start.
	kafkaVars := slices.DeleteFunc(buildKafkaEnvVars(cfg), func(kafkaVar corev1.EnvVar) bool {
		return kafkaVar.ValueFrom != nil && slices.ContainsFunc(testVars, func(testVar corev1.EnvVar) bool {
			return testVar.Name == kafkaVar.Name
		})
	})
	return append(kafkaVars, testVars...)
}

// buildSecretVolumes creates one Volume per distinct Secret in the secret mounts.
func buildSecretVolumes(lt *locustv2.LocustTest) []corev1.Volume {
	if lt.Spec.Env == nil || len(lt.Spec.Env.SecretMounts) == 0 {
		return nil
	}

	volumes := make([]corev1.Volume, 0, len(lt.Spec.Env.SecretMounts))
	seen := make(map[string]bool, len(lt.Spec.Env.SecretMounts))
	for _, sm := range lt.Spec.Env.SecretMounts {
		if seen[sm.Name] {
			continue
		}
		seen[sm.Name] = true
		volumes = append(volumes, corev1.Volume{
			Name: secretVolumeName(sm.Name),
			VolumeSource: corev1.VolumeSource{
				Secret: &corev1.SecretVolumeSource{
					SecretName: sm.Name,
				},
			},
		})
	}
	return volumes
}

// buildSecretVolumeMounts creates VolumeMount entries for secret mounts.
func buildSecretVolumeMounts(lt *locustv2.LocustTest) []corev1.VolumeMount {
	if lt.Spec.Env == nil || len(lt.Spec.Env.SecretMounts) == 0 {
		return nil
	}

	mounts := make([]corev1.VolumeMount, 0, len(lt.Spec.Env.SecretMounts))
	for _, sm := range lt.Spec.Env.SecretMounts {
		mounts = append(mounts, corev1.VolumeMount{
			Name:      secretVolumeName(sm.Name),
			MountPath: sm.MountPath,
			ReadOnly:  sm.ReadOnly,
		})
	}
	return mounts
}

// secretVolumeName generates a unique volume name for a secret mount.
// A volume name must be a DNS label, but a Secret name may contain dots and be
// longer. Names that do not fit are sanitised, truncated and given a hash of
// the full Secret name, so that "a.b" and "a-b" stay apart.
func secretVolumeName(secretName string) string {
	name := SecretVolumePrefix + secretName
	if len(validation.IsDNS1123Label(name)) == 0 {
		return name
	}

	sum := sha256.Sum256([]byte(secretName))
	hash := hex.EncodeToString(sum[:])[:secretVolumeHashLength]

	name = strings.ReplaceAll(name, ".", "-")
	if maxLength := validation.DNS1123LabelMaxLength - len(hash) - 1; len(name) > maxLength {
		name = name[:maxLength]
	}
	return strings.TrimRight(name, "-") + "-" + hash
}
