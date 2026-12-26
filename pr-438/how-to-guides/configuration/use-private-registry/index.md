# Use a private image registry

Pull custom Locust images from private container registries like Docker Hub, GitHub Container Registry, or AWS ECR.

## Prerequisites

- Registry credentials (username/password or access token)
- Custom Locust image pushed to private registry

## Create image pull secret

Store the registry credentials in a Kubernetes secret, in the same namespace as the LocustTest that uses it:

```bash
kubectl create secret docker-registry my-registry-secret \
  --docker-server=ghcr.io \
  --docker-username=myusername \
  --docker-password=ghp_myPersonalAccessToken
```

```bash
kubectl create secret docker-registry my-registry-secret \
  --docker-server=docker.io \
  --docker-username=myusername \
  --docker-password=myAccessToken
```

```bash
# Get ECR login token (expires after 12 hours)
ECR_TOKEN=$(aws ecr get-login-password --region <region>)
kubectl create secret docker-registry my-registry-secret \
  --docker-server=<account-id>.dkr.ecr.<region>.amazonaws.com \
  --docker-username=AWS \
  --docker-password="${ECR_TOKEN}"
```

```bash
# Use JSON key file
kubectl create secret docker-registry my-registry-secret \
  --docker-server=gcr.io \
  --docker-username=_json_key \
  --docker-password="$(cat key.json)"
```

## Reference secret in LocustTest

Add `imagePullSecrets` to your LocustTest CR:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: private-registry-test
spec:
  image: ghcr.io/mycompany/locust-custom:v1.2.3  # Private image
  imagePullSecrets:  # Reference the secret
    - name: my-registry-secret
  testFiles:
    configMapRef: my-test
  master:
    command: "--locustfile /lotest/src/test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/test.py"
    replicas: 3
```

## Configure image pull policy

`imagePullPolicy` controls when Kubernetes pulls the image:

```yaml
spec:
  image: ghcr.io/mycompany/locust-custom:latest
  imagePullPolicy: Always  # Pull image every time
```

| Policy                   | Behavior                          | When to use                                                 |
| ------------------------ | --------------------------------- | ----------------------------------------------------------- |
| `Always`                 | Pull image on every pod creation  | Development with `:latest` tag or frequently updated images |
| `IfNotPresent` (default) | Pull only if not cached locally   | Stable versioned images                                     |
| `Never`                  | Never pull, use cached image only | Pre-loaded images or air-gapped environments                |

The default is `IfNotPresent` for `:latest` too, so set `Always` if you use that tag.

## Troubleshoot ImagePullBackOff

If pods fail with `ImagePullBackOff`, read their events:

```bash
kubectl describe pod -l performance-test-name=private-registry-test | grep -A 10 "Events:"
```

| Message                                         | Fix                                                                                                                                 |
| ----------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `unauthorized: authentication required`         | Verify that the credentials in the secret are correct, and that `imagePullSecrets` names this secret. Recreate the secret if needed |
| `manifest unknown: manifest unknown`            | Verify image name, tag, and registry URL                                                                                            |
| `Couldn't find key .dockerconfigjson in Secret` | `imagePullSecrets` names a secret of another type. Use one created with `kubectl create secret docker-registry`                     |
| `dial tcp: i/o timeout`                         | Check that network policies allow egress to the registry: `kubectl get networkpolicies`                                             |
