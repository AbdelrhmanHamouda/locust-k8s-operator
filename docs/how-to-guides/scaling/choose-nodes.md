---
title: Choose the nodes
description: Run Locust pods on certain Kubernetes nodes with a node selector, node affinity or tolerations, for example on a dedicated pool or on spot instances.
---

# Choose the nodes

`spec.scheduling` decides on which nodes the master and the workers of a test run. On nodes of their own, the workers don't compete with other pods for CPU, which protects those pods and makes the results more reliable.

| Goal | Use |
|------|-----|
| Run only on nodes that have certain labels | [Node selector](#node-selector) |
| Accept one of several values, exclude nodes, or state a preference that the scheduler may ignore | [Node affinity](#node-affinity) |
| Run on nodes with a taint, which keeps other pods away | [Tolerations](#tolerations) |
| Run only on a pool that is reserved for load tests | [Tolerations and node affinity together](#example-dedicated-node-pool) |

A toleration only allows pods on a tainted node. It doesn't attract them, so without a node selector or affinity they can run elsewhere too.

## Node selector

Label the nodes:

```bash
kubectl label nodes node-1 node-2 node-3 disktype=ssd
kubectl get nodes -l disktype=ssd
```

Then name the label in the test:

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: checkout-test
  master:
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 5
  scheduling:
    nodeSelector:
      disktype: ssd
```

With several labels, a node must have all of them. Cloud providers set the last two of these on their nodes:

```yaml
spec:
  scheduling:
    nodeSelector:
      disktype: ssd
      node.kubernetes.io/instance-type: c5.2xlarge
      topology.kubernetes.io/zone: us-east-1a
```

## Node affinity

This test runs on two EC2 instance types in one zone. A node must match all expressions of one `nodeSelectorTerms` entry, and any one value of each expression:

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: checkout-test
  master:
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 10
  scheduling:
    affinity:
      nodeAffinity:
        requiredDuringSchedulingIgnoredDuringExecution:  # Hard requirement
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

`scheduling.affinity` also supports `podAffinity` and `podAntiAffinity`. The [production sample](https://github.com/AbdelrhmanHamouda/locust-k8s-operator/blob/master/config/samples/locusttest_v2_production.yaml) has an example with `podAntiAffinity`.

## Tolerations

A taint keeps pods off a node, unless they tolerate it:

```bash
kubectl taint nodes node-1 node-2 node-3 dedicated=load-testing:NoSchedule
kubectl describe node node-1 | grep Taints
```

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: checkout-test
  master:
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 10
  scheduling:
    tolerations:
      - key: dedicated
        operator: Equal
        value: load-testing
        effect: NoSchedule
```

- `Equal` matches one value. The toleration above matches the taint `dedicated=load-testing:NoSchedule`.
- `Exists` matches any value, so leave out `value`. With `key: dedicated` it also matches `dedicated=anything:NoSchedule`.

The effect of the taint decides what happens to pods that don't tolerate it. `NoSchedule` is the right one for dedicated nodes:

| Effect | Pods without a toleration |
|--------|----------|
| `NoSchedule` | New pods won't be scheduled on the node |
| `PreferNoSchedule` | The scheduler tries to avoid the node |
| `NoExecute` | Pods that already run on the node are evicted as well |

To remove a taint, repeat the command with a minus at the end:

```bash
kubectl taint nodes node-1 dedicated=load-testing:NoSchedule-
```

## A pool reserved for load tests { #example-dedicated-node-pool }

Taint the nodes to keep other pods away, and label them so that affinity can select them:

```bash
kubectl taint nodes node-1 node-2 node-3 dedicated=load-testing:NoSchedule --overwrite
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
                    - load-testing
    tolerations:
      - key: dedicated
        operator: Equal
        value: load-testing
        effect: NoSchedule
```

## Spot instances { #example-spot-instances }

A test can have several tolerations:

```yaml
spec:
  scheduling:
    tolerations:
      - key: cloud.google.com/gke-spot         # GKE
        operator: Exists
        effect: NoSchedule
      - key: eks.amazonaws.com/capacityType    # EKS
        operator: Equal
        value: SPOT
        effect: NoSchedule
```

They only have an effect if the spot nodes have these taints. EKS doesn't add one by default, so configure it on the node group.

## Clusters with an autoscaler { #autoscaler }

An autoscaler can evict the pods of a test to remove a node that isn't full. If it was the master pod, the test fails with [`MasterDisrupted`](../../reference/status.md#MasterDisrupted). If it was a worker pod, the test fails with [`TestFailed`](../../reference/status.md#TestFailed) or goes on without it, and can then pass with less load than planned. These annotations prevent it:

```yaml
spec:
  master:
    annotations:
      cluster-autoscaler.kubernetes.io/safe-to-evict: "false"  # Cluster Autoscaler and GKE
      karpenter.sh/do-not-disrupt: "true"                      # Karpenter
  worker:
    annotations:
      cluster-autoscaler.kubernetes.io/safe-to-evict: "false"
      karpenter.sh/do-not-disrupt: "true"
```

They don't protect against the loss of a spot instance, and not in every cluster against upgrades and the expiry of nodes. The operator doesn't set them by itself, because they have a price:

- The autoscaler doesn't remove the node to save costs while such a pod runs, so a test that never ends keeps its node. With Karpenter, it can also hold up the upgrade and the expiry of the node, unless the NodePool has a `terminationGracePeriod`.
- On GKE Autopilot, `safe-to-evict: "false"` isn't possible for Spot pods and has [other limits](https://docs.cloud.google.com/kubernetes-engine/docs/how-to/extended-duration-pods#limitations).

## Nodes under maintenance { #noexecute-effect }

`NoExecute` also evicts pods that already run on the node, for example before maintenance. With `tolerationSeconds`, a pod may stay for a while:

```yaml
spec:
  scheduling:
    tolerations:
      - key: maintenance
        operator: Equal
        value: scheduled
        effect: NoExecute
        tolerationSeconds: 300  # Evicted after 5 minutes
```

## Check where the pods run { #verify-node-placement }

```bash
# The NODE column shows where the pods run
kubectl get pods -l performance-test-name=checkout -o wide

# The nodes that have the label
kubectl get nodes -l workload-type=load-testing

# The tolerations of a pod
kubectl get pod <pod-name> -o jsonpath='{.spec.tolerations}'
```

## If pods stay `Pending` { #troubleshoot-scheduling-failures }

Read their events:

```bash
kubectl describe pod <pod-name> | grep -A 10 "Events:"
```

| `FailedScheduling` message | Cause | Fix |
|----------------------------|-------|-----|
| `didn't match Pod's node affinity/selector` | No node has the label, or its key or value is spelled differently in the LocustTest | Compare with `kubectl get nodes --show-labels`, and label at least one node |
| `had taint {dedicated: load-testing}` | The toleration is missing, or its key, value or effect differs from the taint. All of them are case-sensitive | Compare with the taints in `kubectl describe node <node-name>` |
| `Insufficient cpu`, `Insufficient memory` | The matching nodes are full | Add nodes or reduce the resource requests |

After 2 minutes the test has failed, and its pods can still start and send load once the cause is gone. Delete the LocustTest first, correct the cause, then create it again.

If the pods ignore the settings, they may be turned off for the whole operator. The Helm value `locustPods.affinityInjection` (environment variable `ENABLE_AFFINITY_CR_INJECTION`) controls affinity, and `locustPods.tolerationsInjection` (`ENABLE_TAINT_TOLERATIONS_CR_INJECTION`) controls tolerations. Both are on by default.
