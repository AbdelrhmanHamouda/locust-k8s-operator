---
title: Test Kafka
description: Load test Kafka or AWS MSK with Locust on Kubernetes, with SASL credentials from a Secret and a test script that reports each message as a request.
---

# Test Kafka

Locust can send messages to Kafka as well as HTTP requests. The test needs an image with a Kafka client, the connection settings as environment variables, and a script that reports each message to Locust. AWS MSK with SASL/SCRAM works the same way.

## Build an image with a Kafka client { #prerequisites }

The `locustio/locust` images don't contain a Kafka client. The script on this page uses `kafka-python`:

```dockerfile
FROM locustio/locust:2.43.3
RUN pip install kafka-python
```

[locust-plugins](https://github.com/SvenskaSpel/locust-plugins) and similar libraries work too, and give full control over the settings of the client.

## Describe the test { #configure-per-test-override }

Create a Secret with the password in the namespace of the test:

```bash
kubectl create secret generic kafka-test-creds \
  --from-literal=password='my-kafka-password'
```

```yaml title="kafka-test.yaml"
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: kafka-test
spec:
  image: registry.example.com/locust-kafka:2.43.3  # The image with the Kafka client
  testFiles:
    configMapRef: kafka-test-script
  master:
    command: "--locustfile /lotest/src/kafka_test.py --host https://api.example.com --users 10 --spawn-rate 2 --run-time 5m"
  worker:
    command: "--locustfile /lotest/src/kafka_test.py"
    replicas: 5
  env:
    variables:
      - name: KAFKA_BOOTSTRAP_SERVERS
        value: "kafka-broker1:9092"
      - name: KAFKA_SECURITY_ENABLED
        value: "true"
      - name: KAFKA_SECURITY_PROTOCOL_CONFIG
        value: "SASL_SSL"
      - name: KAFKA_SASL_MECHANISM
        value: "SCRAM-SHA-512"
      - name: KAFKA_USERNAME
        value: "load-test"
      - name: KAFKA_PASSWORD
        valueFrom:
          secretKeyRef:
            name: kafka-test-creds
            key: password
```

For AWS MSK with SASL/SCRAM, use the brokers of the cluster, for example `b-1.mycluster.kafka.us-east-1.amazonaws.com:9096`, and keep `SCRAM-SHA-512`, the only mechanism that MSK supports.

## Write the test script { #use-in-locust-test-script }

The script measures each message and reports it with `events.request.fire`, so that it shows up in the statistics like a request:

```python
# kafka_test.py
import os
import time
from locust import User, task, between
from kafka import KafkaProducer, KafkaConsumer
import json

class KafkaUser(User):
    wait_time = between(1, 3)

    def on_start(self):
        """Initialize Kafka producer from the environment variables."""
        bootstrap_servers = os.getenv('KAFKA_BOOTSTRAP_SERVERS').split(',')

        security_enabled = os.getenv('KAFKA_SECURITY_ENABLED', 'false').lower() == 'true'

        if security_enabled:
            # Use authenticated connection
            # Note: kafka-python uses sasl_plain_username/sasl_plain_password
            # for all SASL mechanisms (PLAIN, SCRAM-SHA-256, SCRAM-SHA-512),
            # not just PLAIN. The parameter names are misleading.
            self.producer = KafkaProducer(
                bootstrap_servers=bootstrap_servers,
                security_protocol=os.getenv('KAFKA_SECURITY_PROTOCOL_CONFIG', 'SASL_SSL'),
                sasl_mechanism=os.getenv('KAFKA_SASL_MECHANISM', 'SCRAM-SHA-512'),
                sasl_plain_username=os.getenv('KAFKA_USERNAME'),
                sasl_plain_password=os.getenv('KAFKA_PASSWORD'),
                value_serializer=lambda v: json.dumps(v).encode('utf-8')
            )
        else:
            # Use unauthenticated connection
            self.producer = KafkaProducer(
                bootstrap_servers=bootstrap_servers,
                value_serializer=lambda v: json.dumps(v).encode('utf-8')
            )

    @task
    def produce_message(self):
        """Send a message to Kafka."""
        message = {
            'user_id': 12345,
            'action': 'view_product',
            'timestamp': '2026-02-12T10:30:00Z'
        }

        start = time.perf_counter()
        future = self.producer.send('user-events', value=message)
        try:
            record_metadata = future.get(timeout=10)
            # Track success
            self.environment.events.request.fire(
                request_type="KAFKA",
                name="produce_message",
                response_time=(time.perf_counter() - start) * 1000,
                response_length=len(str(message)),
                exception=None,
                context={}
            )
        except Exception as e:
            # Track failure
            self.environment.events.request.fire(
                request_type="KAFKA",
                name="produce_message",
                response_time=0,
                response_length=0,
                exception=e,
                context={}
            )
```

```bash
kubectl create configmap kafka-test-script --from-file=kafka_test.py
kubectl apply -f kafka-test.yaml
```

## Environment variables { #available-environment-variables }

The operator sets these variables in every Locust pod, with their defaults if nobody configures Kafka, such as `localhost:9092` and `KAFKA_SECURITY_ENABLED=false`:

| Variable | Description | Example values |
|----------|-------------|----------------|
| `KAFKA_BOOTSTRAP_SERVERS` | Addresses of the brokers | `broker1:9092,broker2:9092` |
| `KAFKA_SECURITY_ENABLED` | Whether security is enabled | `true`, `false` |
| `KAFKA_SECURITY_PROTOCOL_CONFIG` | Security protocol | `PLAINTEXT`, `SASL_PLAINTEXT`, `SASL_SSL`, `SSL` |
| `KAFKA_SASL_MECHANISM` | Authentication mechanism | `PLAIN`, `SCRAM-SHA-256`, `SCRAM-SHA-512` |
| `KAFKA_USERNAME` | Username | `kafka-user` |
| `KAFKA_PASSWORD` | Password | `kafka-password` |
| `KAFKA_SASL_JAAS_CONFIG` | Raw JAAS configuration for advanced authentication | `org.apache.kafka.common.security.scram.ScramLoginModule required;` |

Variables in `spec.env.variables` of a test win over these values. Variables from `spec.env.secretRefs` and `spec.env.configMapRefs` don't.

## Settings for all tests { #configure-at-operator-level-helm }

!!! warning "Deprecated"
    The Kafka settings in the Helm values will be removed in a future release, so configure new tests as above.

The operator can set the variables for all tests from its Helm values:

```yaml title="values.yaml"
kafka:
  enabled: true
  bootstrapServers: "kafka-broker1:9092,kafka-broker2:9092"
  security:
    enabled: true
    protocol: "SASL_SSL"        # Default: SASL_PLAINTEXT. Options: PLAINTEXT, SASL_PLAINTEXT, SASL_SSL, or SSL
    saslMechanism: "SCRAM-SHA-512"  # PLAIN, SCRAM-SHA-256, or SCRAM-SHA-512
    jaasConfig: ""                  # Optional: raw JAAS config string for advanced auth
  credentials:
    secretName: "kafka-credentials"    # Name of a Secret in the namespace of the operator
    usernameKey: "username"            # Key in Secret for username (default: "username")
    passwordKey: "password"            # Key in Secret for password (default: "password")
```

```bash
helm upgrade --install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

!!! warning "The username and password are in the pod spec"
    By default, the operator writes both in plain text into the pod spec of every test, where anyone who may read pods in that namespace can see them, even without access to Secrets. To avoid this, use a Secret in the namespace of the test.

### Use a Secret in the namespace of the test

With `useTestNamespaceSecret`, the pods refer to a Secret in their own namespace, and the operator doesn't get the username and password:

```yaml title="values.yaml"
kafka:
  enabled: true
  bootstrapServers: "kafka-broker1:9092,kafka-broker2:9092"
  security:
    enabled: true
  credentials:
    secretName: "kafka-credentials"
    useTestNamespaceSecret: true
```

Create the Secret in every namespace that has tests before turning this on:

```bash
kubectl create secret generic kafka-credentials \
  --namespace <test-namespace> \
  --from-literal=username='my-kafka-user' \
  --from-literal=password='my-kafka-password'
```

- **All tests need the Secret**, also those that don't use Kafka. If it or one of its keys is missing, the test fails with the reason [`ConfigurationError`](../security/inject-secrets.md#troubleshooting). Only a test that sets both `KAFKA_USERNAME` and `KAFKA_PASSWORD` [itself](#configure-per-test-override) doesn't need it.
- **Tests that already exist don't change.** Their pod specs contain the username and password until the tests are deleted.
- **`jaasConfig` is always plain text** in the pod spec, so don't put credentials in it.

If the operator was installed without the chart, set `KAFKA_CREDENTIALS_SECRET` to the name of the Secret on the operator. `KAFKA_USERNAME_KEY` and `KAFKA_PASSWORD_KEY` are its keys, by default `username` and `password`.

## If the connection fails { #troubleshoot-connection-issues }

Check the variables in a worker pod:

```bash
WORKER_POD=$(kubectl get pod -l performance-test-pod-name=kafka-test-worker -o jsonpath='{.items[0].metadata.name}')

# This prints the password too
kubectl exec $WORKER_POD -- env | grep KAFKA_
```

Then check that the pod can reach the broker:

```bash
kubectl exec $WORKER_POD -- python -c \
  "import socket; socket.create_connection(('kafka-broker1', 9092), 5); print('ok')"
```

| Error | What to check |
|-------|---------------|
| `KafkaTimeoutError: Unable to bootstrap`, or `NoBrokersAvailable` before version 3 of `kafka-python` | `KAFKA_BOOTSTRAP_SERVERS`, network policies, and that `KAFKA_SECURITY_PROTOCOL_CONFIG` matches the port of the broker. If they are right, the credentials |
| `SaslAuthenticationFailedError` | `KAFKA_USERNAME`, `KAFKA_PASSWORD` and `KAFKA_SASL_MECHANISM` |
