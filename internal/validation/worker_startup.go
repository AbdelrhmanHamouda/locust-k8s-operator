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

package validation

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	locustv2 "github.com/AbdelrhmanHamouda/locust-k8s-operator/api/v2"
	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/locustargs"
)

const envMasterBindPort = "LOCUST_MASTER_BIND_PORT"

// ValidateWorkerStartup repeats the rules of the CRD for worker.startup, in case
// the cluster has an incomplete one, and checks what MasterReady needs from the
// rest of the spec. The webhook uses it, and the operator does too, because the
// webhook is optional.
func ValidateWorkerStartup(lt *locustv2.LocustTest) error {
	startup := lt.Spec.Worker.Startup
	if startup == nil {
		return nil
	}
	switch startup.Policy {
	case "", locustv2.StartupPolicyParallel, locustv2.StartupPolicyMasterReady:
	default:
		return fmt.Errorf("worker.startup.policy must be %s or %s, not %q",
			locustv2.StartupPolicyParallel, locustv2.StartupPolicyMasterReady, startup.Policy)
	}
	if startup.Timeout != nil && startup.Timeout.Duration <= 0 {
		return errors.New("worker.startup.timeout must be greater than 0")
	}
	if !lt.Spec.Worker.WaitsForMaster() {
		if startup.Timeout != nil {
			return fmt.Errorf("worker.startup.timeout needs worker.startup.policy %s", locustv2.StartupPolicyMasterReady)
		}
		return nil
	}
	return validateMasterBindPort(lt)
}

// validateMasterBindPort refuses a master that listens on a port that the
// readiness probe does not look at. A value that is not a number is left alone: it
// is a reference to a variable, or Locust refuses it.
func validateMasterBindPort(lt *locustv2.LocustTest) error {
	name, value, places := masterBindPort(lt)
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || port == locustv2.MasterPort {
		return nil
	}
	return fmt.Errorf("worker.startup.policy %s needs a master that listens on port %d, but %s is %d: remove it from %s",
		locustv2.StartupPolicyMasterReady, locustv2.MasterPort, name, port, places)
}

// masterBindPort returns the setting that decides on which port the master
// listens, its value, and where it can be. The value is empty if the spec does not
// show it.
func masterBindPort(lt *locustv2.LocustTest) (name, value, places string) {
	// Locust prefers the command line to the environment
	if value := locustargs.MasterBindPort(masterArgs(&lt.Spec.Master)); value != "" {
		return locustargs.FlagMasterBindPort, value, "master.command and master.extraArgs"
	}
	// The last variable with the name counts, and the operator puts env.variables
	// last
	if lt.Spec.Env != nil {
		for _, env := range slices.Backward(lt.Spec.Env.Variables) {
			if env.Name == envMasterBindPort {
				return env.Name, env.Value, "env.variables"
			}
		}
	}
	if otelCfg := lt.EnabledOTel(); otelCfg != nil {
		return envMasterBindPort, otelCfg.ExtraEnvVars[envMasterBindPort], "observability.openTelemetry.extraEnvVars"
	}
	return "", "", ""
}
