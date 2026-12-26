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

package v2

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AbdelrhmanHamouda/locust-k8s-operator/internal/locustargs"
)

const (
	// DefaultStartupTimeout is how long workers wait for the master if the test
	// does not say so.
	DefaultStartupTimeout = 5 * time.Minute

	// MasterPort is where the master listens for workers.
	MasterPort = 5557

	envMasterBindPort = "LOCUST_MASTER_BIND_PORT"
)

// WaitsForMaster reports whether the workers start only once the master is ready.
func (w *WorkerSpec) WaitsForMaster() bool {
	return w.Startup != nil && w.Startup.Policy == StartupPolicyMasterReady
}

// ValidateWorkerStartup repeats the rules of the CRD for worker.startup, in case
// the cluster has an incomplete one, and checks what MasterReady needs from the
// rest of the spec. The webhook uses it, and the operator does too, because the
// webhook is optional.
func ValidateWorkerStartup(lt *LocustTest) error {
	startup := lt.Spec.Worker.Startup
	if startup == nil {
		return nil
	}
	switch startup.Policy {
	case "", StartupPolicyParallel, StartupPolicyMasterReady:
	default:
		return fmt.Errorf("worker.startup.policy must be %s or %s, not %q",
			StartupPolicyParallel, StartupPolicyMasterReady, startup.Policy)
	}
	if startup.Timeout != nil && startup.Timeout.Duration <= 0 {
		return errors.New("worker.startup.timeout must be greater than 0")
	}
	if !lt.Spec.Worker.WaitsForMaster() {
		if startup.Timeout != nil {
			return fmt.Errorf("worker.startup.timeout needs worker.startup.policy %s", StartupPolicyMasterReady)
		}
		return nil
	}
	return validateMasterBindPort(lt)
}

// validateMasterBindPort refuses a master that listens on a port that the
// readiness probe does not look at. A value that is not a number is left alone: it
// is a reference to a variable, or Locust refuses it.
func validateMasterBindPort(lt *LocustTest) error {
	name, value, places := masterBindPort(lt)
	port, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || port == MasterPort {
		return nil
	}
	return fmt.Errorf("worker.startup.policy %s needs a master that listens on port %d, but %s is %d: remove it from %s",
		StartupPolicyMasterReady, MasterPort, name, port, places)
}

// masterBindPort returns the setting that decides on which port the master
// listens, its value, and where it can be. The value is empty if the spec does not
// show it.
func masterBindPort(lt *LocustTest) (name, value, places string) {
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
	if o := lt.Spec.Observability; o != nil && o.OpenTelemetry != nil && o.OpenTelemetry.Enabled {
		return envMasterBindPort, o.OpenTelemetry.ExtraEnvVars[envMasterBindPort], "observability.openTelemetry.extraEnvVars"
	}
	return "", "", ""
}
