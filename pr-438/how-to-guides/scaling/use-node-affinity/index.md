# Use node affinity for dedicated test nodes

Schedule Locust pods only on certain nodes, for example a dedicated pool, one availability zone or some instance types.

If all you need is that a node has certain labels, use a [node selector](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-selector/index.md) instead. Node affinity can also match one of several values, exclude nodes, and state preferences that the scheduler may ignore.

The operator applies affinity from the LocustTest by default. The Helm value `locustPods.affinityInjection` (environment variable `ENABLE_AFFINITY_CR_INJECTION` on the operator) turns that off.

## Label your nodes

```bash
# Label nodes for load testing
kubectl label nodes node-1 workload-type=load-testing
kubectl label nodes node-2 workload-type=load-testing
kubectl label nodes node-3 workload-type=load-testing

# Verify labels
kubectl get nodes --show-labels | grep workload-type
```

## Configure node affinity

Add `scheduling.affinity.nodeAffinity` to your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: affinity-test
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
    affinity:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:  # Hard requirement
          nodeSelectorTerms:
            - matchExpressions:
                - key: workload-type
                  operator: In
                  values:
                    - load-testing  # Only schedule on nodes with this label
```

Apply the configuration:

```bash
kubectl apply -f locusttest-affinity.yaml
```

## Multiple requirements

A node must match all expressions of one `nodeSelectorTerms` entry, and any one value of each expression. This example selects two EC2 instance types in one zone, using labels that cloud providers set on their nodes:

```yaml
spec:
  scheduling:
    affinity:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:
          nodeSelectorTerms:
            - matchExpressions:
                - key: node.kubernetes.io/instance-type
                  operator: In
                  values:
                    - c5.2xlarge
                    - c5.4xlarge
                - key: topology.kubernetes.io/zone
                  operator: In
                  values:
                    - us-east-1a
```

`scheduling.affinity` also supports `podAffinity` and `podAntiAffinity`. See the [production sample](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/config/samples/locusttest_v2_production.yaml) for an example with `podAntiAffinity`.

If the nodes also have taints, add [tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/#example-dedicated-node-pool).

## Verify node placement

Compare the NODE column with your labeled nodes:

```bash
kubectl get pods -l performance-test-name=affinity-test -o wide
kubectl get nodes -l workload-type=load-testing
```

## Troubleshoot scheduling failures

This applies to node affinity, node selectors and tolerations. If pods remain `Pending`, read their events:

```bash
kubectl describe pod <pod-name> | grep -A 10 "Events:"
```

| `FailedScheduling` message                  | Cause                                                                                                         | Fix                                                                         |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| `didn't match Pod's node affinity/selector` | No node has the label, or its key or value is spelled differently in the LocustTest                           | Compare with `kubectl get nodes --show-labels`, and label at least one node |
| `had taint {dedicated: load-testing}`       | The toleration is missing, or its key, value or effect differs from the taint. All of them are case-sensitive | Compare with the taints in `kubectl describe node <node-name>`              |
| `Insufficient cpu`, `Insufficient memory`   | The matching nodes are full                                                                                   | Add nodes or reduce the resource requests                                   |
