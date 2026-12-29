---
title: Use a runtime class
description: Run Locust master and worker pods in a sandboxed container runtime such as gVisor or Kata Containers, for one test or for all tests of the operator.
---

# Use a runtime class

With a runtime class, the pods of a test run in another container runtime, such as gVisor or Kata Containers. Use one if a security policy requires a sandbox for third-party or user-supplied code, because the workers run whatever Python is in the locustfile. GKE Sandbox and similar platforms offer their sandbox as a runtime class too.

The [RuntimeClass](https://kubernetes.io/docs/concepts/containers/runtime-class/) must exist in the cluster, because pods that name a missing one are never created:

```console
$ kubectl get runtimeclass
NAME     HANDLER   AGE
gvisor   runsc     42d
```

!!! warning "Lower throughput"
    Sandboxed runtimes intercept system calls, and a load generator makes many of them, so expect less throughput per worker and [measure it again](scale-workers.md#calculate-worker-count) before relying on results.

## For one test { #configure-per-test-cr-field }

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
    runtimeClassName: gvisor
```

The field applies to the master and the workers. The value must be a valid [DNS-1123 subdomain](https://kubernetes.io/docs/concepts/overview/working-with-objects/names/#dns-subdomain-names) or an empty string, otherwise the API server rejects the test.

Check that the pods have the class:

```bash
kubectl get pods -l performance-test-name=checkout \
  -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.runtimeClassName}{"\n"}{end}'
```

## For all tests { #configure-an-operator-wide-default }

```yaml title="values.yaml"
locustPods:
  runtimeClassName: gvisor
```

This sets the environment variable `DEFAULT_RUNTIME_CLASS_NAME` on the operator. The operator checks the value when it starts and refuses to start if it is not a valid DNS-1123 subdomain, so that a typo doesn't break every test.

What a test sets wins over this default:

| `scheduling.runtimeClassName` of the test | Result |
| --- | --- |
| A name | The pods use that class |
| Not set | The pods use the default of the operator, if there is one |
| `""` | The pods use the default runtime of the cluster, even if the operator has a default |

```yaml
spec:
  scheduling:
    runtimeClassName: ""  # Ignore the default of the operator
```

!!! warning "The default can't enforce a sandbox"
    Anyone who can create a LocustTest can name another class or opt out with `""`. If every Locust pod has to run in a sandbox, enforce it at admission with a policy engine such as [Kyverno](https://kyverno.io/) or a [ValidatingAdmissionPolicy](https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/), which can reject pods without the required class whatever the LocustTest says. Limiting who may create LocustTests with RBAC helps, but doesn't replace that.

## For the operator itself { #sandbox-the-operator-pod-itself }

```yaml title="values.yaml"
runtimeClassName: gvisor
```

This value is at the top level. It only affects the operator pods, not the pods of the tests.

## Limits

- **The class is fixed when the operator creates the Jobs.** To change it, delete the LocustTest and create it again.
- **`locust.io/v1` doesn't have the field.** A LocustTest that is read and written through the v1 API loses it, so an explicit `""` turns into the default of the operator again.

## If the pods don't start { #troubleshoot-runtime-failures }

**The RuntimeClass doesn't exist.** The API server refuses the pods, so there are none to look at. The events are on the Jobs:

```console
$ kubectl describe job --show-events checkout-master checkout-worker
Warning  FailedCreate  ... pod rejected: RuntimeClass "gvisor" not found
```

The test [doesn't fail by itself](../../how_does_it_work.md#when-the-pods-cannot-be-created). Kubernetes keeps trying, so the pods start once the runtime is installed and the RuntimeClass exists. If the name is wrong, delete the LocustTest and create it again with the right one.

**No node has the runtime.** The RuntimeClass exists, but its handler, such as `runsc`, is not installed on the node. The pod is created, and `kubectl describe pod` shows the event `FailedCreatePodSandBox`. Use the `scheduling` field of the RuntimeClass or a [node selector](choose-nodes.md#node-selector) to run the pods on nodes that have it.
