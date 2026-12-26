# Configure tolerations for tainted nodes

A taint keeps pods off a node, unless they tolerate it. Tolerations let Locust pods run on tainted nodes, such as a dedicated pool for load tests or spot instances.

A toleration doesn't attract pods to those nodes. To run them only there, add [node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md) or a [node selector](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md), as in the [example below](#example-dedicated-node-pool).

The operator applies tolerations from the LocustTest by default. The Helm value `locustPods.tolerationsInjection` (environment variable `ENABLE_TAINT_TOLERATIONS_CR_INJECTION` on the operator) turns that off.

## Taint your nodes

```bash
kubectl taint nodes node-1 node-2 node-3 dedicated=load-testing:NoSchedule

# Verify taints
kubectl describe node node-1 | grep Taints
```

**Taint effects:**

| Effect             | Behavior                                          |
| ------------------ | ------------------------------------------------- |
| `NoSchedule`       | New pods without toleration won't be scheduled    |
| `PreferNoSchedule` | Scheduler tries to avoid placing pods here (soft) |
| `NoExecute`        | Existing pods without toleration are evicted      |

**Recommendation:** Use `NoSchedule` for dedicated test nodes.

## Configure tolerations

Add `scheduling.tolerations` to your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: toleration-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: my-test
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 10
  scheduling:
    tolerations:
      - key: dedicated
        operator: Equal
        value: load-testing
        effect: NoSchedule
```

Apply the configuration:

```bash
kubectl apply -f locusttest-toleration.yaml
```

## Toleration operators

- `Equal` matches one value. The toleration above matches the taint `dedicated=load-testing:NoSchedule`.
- `Exists` matches any value, so leave out `value`. With `key: dedicated` it also matches `dedicated=anything:NoSchedule`.

## Example: Dedicated node pool

Taint the nodes to keep other pods away, and label them so that affinity can select them:

```bash
kubectl taint nodes node-1 node-2 node-3 dedicated=load-testing:NoSchedule
kubectl label nodes node-1 node-2 node-3 workload-type=load-testing
```

Then set both in the LocustTest:

```yaml
spec:
  scheduling:
    affinity:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: workload-type
                  operator: In
                  values:
                    - load-testing  # Target labeled nodes
    tolerations:
      - key: dedicated
        operator: Equal
        value: load-testing
        effect: NoSchedule  # Tolerate the taint
```

## Example: Spot instances

A test can have several tolerations:

```yaml
spec:
  scheduling:
    tolerations:
      - key: cloud.google.com/gke-preemptible  # GKE
        operator: Exists
        effect: NoSchedule
      - key: eks.amazonaws.com/capacityType    # EKS
        operator: Equal
        value: SPOT
        effect: NoSchedule
```

They only have an effect if your spot nodes have these taints. EKS doesn't add one by default, so configure it on the node group.

## NoExecute effect

`NoExecute` also evicts pods that already run on the node, for example before maintenance. With `tolerationSeconds`, a pod may stay for a while:

```yaml
spec:
  scheduling:
    tolerations:
      - key: maintenance
        operator: Equal
        value: scheduled
        effect: NoExecute
        tolerationSeconds: 300  # Pod survives 5 minutes, then evicted
```

## Verify tolerations and node placement

```bash
# Show pod placement
kubectl get pods -l performance-test-name=toleration-test -o wide

# Verify pod tolerations
kubectl get pod <pod-name> -o jsonpath='{.spec.tolerations}'
```

If pods remain `Pending`, see [Troubleshoot scheduling failures](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/#troubleshoot-scheduling-failures).

## Remove taints

```bash
# Note the trailing minus (-)
kubectl taint nodes node-1 dedicated=load-testing:NoSchedule-
```
