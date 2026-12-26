# Use node selector for simple node targeting

Schedule Locust pods only on nodes that have certain labels.

A node must have all labels of the selector. To match one of several values, exclude nodes or state a preference, use [node affinity](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/index.md).

## Label your nodes

```bash
kubectl label nodes node-1 node-2 node-3 disktype=ssd

# Verify labels
kubectl get nodes -l disktype=ssd
```

## Configure node selector

Add `scheduling.nodeSelector` to your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: nodeselector-test
spec:
  image: locustio/locust:2.43.3
  testFiles:
    configMapRef: my-test
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 5
  scheduling:
    nodeSelector:
      disktype: ssd  # Only schedule on nodes with this label
```

Apply the configuration:

```bash
kubectl apply -f locusttest-nodeselector.yaml
```

## Multiple labels (AND logic)

```yaml
spec:
  scheduling:
    nodeSelector:
      disktype: ssd                                 # Must have SSD
      node.kubernetes.io/instance-type: c5.2xlarge  # AND must be this instance type
      topology.kubernetes.io/zone: us-east-1a       # AND must be in this zone
```

Cloud providers set the last two labels on their nodes.

If the nodes also have taints, add [tolerations](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/configure-tolerations/index.md) next to `nodeSelector`.

## Verify node placement

```bash
# The NODE column shows where the pods run
kubectl get pods -l performance-test-name=nodeselector-test -o wide
```

If pods remain `Pending`, see [Troubleshoot scheduling failures](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/scaling/use-node-affinity/#troubleshoot-scheduling-failures).
