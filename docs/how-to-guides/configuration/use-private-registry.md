---
title: Use a private registry
description: Pull a custom Locust image from a private registry such as GitHub Container Registry, Docker Hub, AWS ECR or Google Container Registry.
---

# Use a private registry

If the Locust image is in a private registry, the pods need credentials to pull it. They come from a Secret that the LocustTest names in `imagePullSecrets`.

## Create the Secret { #create-image-pull-secret }

Create it in the namespace of the test:

=== "GitHub Container Registry"

    ```bash
    kubectl create secret docker-registry my-registry-secret \
      --docker-server=ghcr.io \
      --docker-username=myusername \
      --docker-password=ghp_myPersonalAccessToken
    ```

=== "Docker Hub"

    ```bash
    kubectl create secret docker-registry my-registry-secret \
      --docker-server=docker.io \
      --docker-username=myusername \
      --docker-password=myAccessToken
    ```

=== "AWS ECR"

    ```bash
    # Get ECR login token (expires after 12 hours)
    ECR_TOKEN=$(aws ecr get-login-password --region <region>)
    kubectl create secret docker-registry my-registry-secret \
      --docker-server=<account-id>.dkr.ecr.<region>.amazonaws.com \
      --docker-username=AWS \
      --docker-password="${ECR_TOKEN}"
    ```

=== "Google Container Registry"

    ```bash
    # Use JSON key file
    kubectl create secret docker-registry my-registry-secret \
      --docker-server=gcr.io \
      --docker-username=_json_key \
      --docker-password="$(cat key.json)"
    ```

## Name it in the test { #reference-secret-in-locusttest }

```yaml title="checkout.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: checkout
spec:
  image: ghcr.io/mycompany/locust-custom:v1.2.3
  imagePullSecrets:
    - name: my-registry-secret
  testFiles:
    configMapRef: checkout-test
  master:
    command: "--locustfile /lotest/src/checkout_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/checkout_test.py"
    replicas: 3
```

## Choose when to pull { #configure-image-pull-policy }

`imagePullPolicy` controls when Kubernetes pulls the image:

| Policy | When Kubernetes pulls | Use it for |
|--------|----------|-------------|
| `IfNotPresent` (default) | Only if the node doesn't have the image | Images with a fixed version |
| `Always` | For every new pod | The tag `:latest`, or images that change often |
| `Never` | Never | Images that are already on the nodes, or clusters without internet access |

The default is `IfNotPresent` for `:latest` too, so set `Always` with that tag:

```yaml
spec:
  image: ghcr.io/mycompany/locust-custom:latest
  imagePullPolicy: Always
```

## If the image can't be pulled { #troubleshoot-imagepullbackoff }

The pods then have the status `ImagePullBackOff`, and their events say why:

```bash
kubectl describe pod -l performance-test-name=checkout | grep -A 10 "Events:"
```

| Message | Fix |
|---------|-----|
| `unauthorized: authentication required` | Check the credentials in the Secret, and that `imagePullSecrets` names this Secret. Create it again if needed |
| `manifest unknown: manifest unknown` | Check the name, the tag and the registry of the image |
| `Couldn't find key .dockerconfigjson in Secret` | `imagePullSecrets` names a Secret of another type. Use one created with `kubectl create secret docker-registry` |
| `dial tcp: i/o timeout` | Check that network policies allow egress to the registry: `kubectl get networkpolicies` |

After 2 minutes the test has failed, and its pods can still start and send load once the cause is gone. Delete the LocustTest first, correct the cause, then create it again.
