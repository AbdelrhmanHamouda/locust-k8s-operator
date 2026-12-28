# Configure resource limits and requests

Set CPU and memory requests and limits for all tests in the Helm values, or for one test in its LocustTest.

## Set global defaults via Helm

Configure default resources for all tests during operator installation:

```yaml
# values.yaml
locustPods:
  resources:
    requests:
      cpu: "250m"            # Guaranteed CPU
      memory: "128Mi"        # Guaranteed memory
      ephemeralStorage: 30M  # Scratch space for logs and temp files
    limits:
      cpu: "1000m"           # Maximum CPU
      memory: "1024Mi"       # Maximum memory
      ephemeralStorage: 50M  # Maximum scratch space. A pod that uses more is evicted
```

Install or upgrade the operator:

```bash
helm upgrade --install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

These are defaults, not a maximum. A test can override them. To cap what tests can use, see [Enforce a maximum](#enforce-a-maximum).

## Configure per-test resources

Override defaults for specific tests using the v2 API. Master and worker pods can have different resource configurations:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: resource-optimized-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: my-test
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
    resources:
      requests:
        memory: "256Mi"    # Master needs less memory
        cpu: "100m"        # Master is not CPU-intensive
      limits:
        memory: "512Mi"
        cpu: "500m"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 10
    resources:
      requests:
        memory: "512Mi"    # Workers need more memory for load generation
        cpu: "500m"        # Workers are CPU-intensive
      limits:
        memory: "1Gi"
        cpu: "1000m"
```

## Resource precedence chain

The operator resolves resource values using a 3-level precedence chain:

| Priority        | Source                                                       | Scope     | Merge behavior                                  |
| --------------- | ------------------------------------------------------------ | --------- | ----------------------------------------------- |
| **1 (highest)** | CR-level (`spec.master.resources` / `spec.worker.resources`) | Per-test  | Replaces the entire resources block             |
| **2**           | Helm role-specific (`masterResources` / `workerResources`)   | All tests | Individual fields fall back to unified defaults |
| **3 (lowest)**  | Helm unified (`resources`)                                   | All tests | Base defaults for every pod                     |

**Example:** Given these Helm values:

```yaml
locustPods:
  resources:                # Level 3: unified defaults
    requests:
      cpu: "250m"
      memory: "128Mi"
  workerResources:          # Level 2: role-specific override
    requests:
      memory: "512Mi"       # Only memory is overridden
```

Workers get `cpu: "250m"` (from unified) and `memory: "512Mi"` (from role-specific). If a CR also sets `spec.worker.resources`, it replaces the entire block.

## Enforce a maximum

A test can override the Helm values, and a test that sets only `requests` runs without limits. To cap what a team can use, add a LimitRange and a ResourceQuota to the namespace of its tests:

```yaml
apiVersion: v1
kind: LimitRange
metadata:
  name: load-tests
  namespace: team-a
spec:
  limits:
    - type: Container
      max:  # Also the limit of a container that has none
        cpu: "1"
        memory: 1Gi
---
apiVersion: v1
kind: ResourceQuota
metadata:
  name: load-tests
  namespace: team-a
spec:
  hard:  # Enough for one test with 10 workers and the default resources
    limits.cpu: "12"
    limits.memory: 12Gi
```

Kubernetes refuses pods that exceed one of the two. The test then stays `Running` without them, see [My test is Running, but there are no pods](https://abdelrhmanhamouda.github.io/locust-k8s-operator/faq/#my-test-is-running-but-there-are-no-pods).

## Disable CPU limits for performance tests

CPU limits can cause throttling. To let the pods use all available CPU, leave out the `cpu` limit:

```yaml
spec:
  worker:
    resources:
      requests:
        memory: "512Mi"
        cpu: "500m"
      limits:
        memory: "1Gi"  # No CPU limit
```

**Risk:** Pods can consume all available CPU on the node, potentially affecting other workloads. Use with [node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) to isolate tests on dedicated nodes.

## Resource sizing guidelines

Values to start with. Measure your own test and adjust them:

| Pod    | CPU request                                                                     | Memory                                               | Replicas                                                                                                                                                       |
| ------ | ------------------------------------------------------------------------------- | ---------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Master | 100-500m. It coordinates and doesn't generate load                              | 256-512Mi, depending on test complexity and UI usage | Always 1                                                                                                                                                       |
| Worker | 500-1000m, depending on the test script. A Locust process uses at most one core | 512Mi-1Gi, depending on data handling                | Depends on the request rate, see [Scale worker replicas](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/scale-workers/index.md) |

## Verify resource configuration

Check the resources of the master pod:

```bash
kubectl describe pod -l performance-test-pod-name=resource-optimized-test-master | grep -A 10 "Limits:\|Requests:"
```

## Monitor resource usage

Check actual resource consumption:

```bash
# Real-time resource usage
kubectl top pod -l performance-test-name=resource-optimized-test
```

If pods consistently hit memory limits, they'll be OOMKilled. If they hit CPU limits, they'll be throttled (slower performance).
