# Configure Kafka and AWS MSK integration

Configure Locust pods to connect to authenticated Kafka clusters, including AWS MSK, for performance testing of event-driven architectures.

## Prerequisites

- Kafka cluster or AWS MSK cluster accessible from Kubernetes

- Kafka credentials (username/password for SASL authentication)

- A Locust image with a Kafka client. The `locustio/locust` images don't contain one. For the script on this page:

  ```dockerfile
  FROM locustio/locust:2.43.3
  RUN pip install kafka-python
  ```

Deprecated Feature

The operator-level Kafka configuration via Helm values is deprecated and will be removed in a future release. For new deployments, configure Kafka directly in your locustfile using [locust-plugins](https://github.com/SvenskaSpel/locust-plugins) or a similar library. This approach gives you full control over Kafka client settings and is independent of the operator.

## Two-level configuration model

You can configure Kafka in two places:

- **Operator level:** Configure Kafka once during operator installation. The operator injects the settings as environment variables into all Locust pods.
- **Per test:** Set the variables in `spec.env.variables` of a LocustTest. They override the operator-level settings for this test. Variables from `spec.env.secretRefs` and `spec.env.configMapRefs` don't.

## Configure at operator level (Helm)

Set Kafka credentials during operator installation:

```yaml
# values.yaml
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

Install or upgrade the operator:

```bash
helm upgrade --install locust-operator locust-k8s-operator/locust-k8s-operator \
  --namespace locust-system \
  -f values.yaml
```

For AWS MSK with SASL/SCRAM, use the same settings with the brokers of your cluster, for example `b-1.mycluster.kafka.us-east-1.amazonaws.com:9096`.

The username and password are in the pod spec

By default, the operator writes the username and password in plain text into the pod spec of every test. Anyone who may read pods in the namespace of a test can read them there, even without access to Secrets. To avoid this, use a Secret in the namespace of the test.

### Use a Secret in the namespace of the test

With `useTestNamespaceSecret`, the pods refer to a Secret in their own namespace, and the operator doesn't get the username and password:

```yaml
# values.yaml
kafka:
  enabled: true
  bootstrapServers: "kafka-broker1:9092,kafka-broker2:9092"
  security:
    enabled: true
  credentials:
    secretName: "kafka-credentials"
    useTestNamespaceSecret: true
```

Create the Secret in every namespace that has tests before you turn this on:

```bash
kubectl create secret generic kafka-credentials \
  --namespace <test-namespace> \
  --from-literal=username='my-kafka-user' \
  --from-literal=password='my-kafka-password'
```

- **All tests need the Secret**, also those that don't use Kafka. If it or one of its keys is missing, the test fails with the reason [`ConfigurationError`](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/#troubleshooting). Only a test that sets both `KAFKA_USERNAME` and `KAFKA_PASSWORD` [itself](#configure-per-test-override) doesn't need it.
- **Tests that already exist don't change.** Their pod specs contain the username and password until you delete the tests.
- **`jaasConfig` is always plain text** in the pod spec, so don't put credentials in it.

If you install the operator without the chart, set `KAFKA_CREDENTIALS_SECRET` to the name of the Secret on the operator. `KAFKA_USERNAME_KEY` and `KAFKA_PASSWORD_KEY` are its keys, by default `username` and `password`.

## Configure per-test (override)

Override operator-level Kafka configuration for specific tests:

```yaml
apiVersion: locust.io/v2
kind: LocustTest
metadata:
  name: kafka-test
spec:
  image: registry.example.com/locust-kafka:2.43.3  # Your image with a Kafka client
  testFiles:
    configMapRef: kafka-test-script
  master:
    command: "--locustfile /lotest/src/kafka_test.py --host https://api.example.com"
  worker:
    command: "--locustfile /lotest/src/kafka_test.py"
    replicas: 5
  env:
    variables:
      - name: KAFKA_BOOTSTRAP_SERVERS
        value: "different-kafka:9092"  # Override operator setting
      - name: KAFKA_SECURITY_ENABLED
        value: "true"
      - name: KAFKA_SECURITY_PROTOCOL_CONFIG
        value: "SASL_SSL"
      - name: KAFKA_SASL_MECHANISM
        value: "SCRAM-SHA-256"
      - name: KAFKA_USERNAME
        value: "test-specific-user"
      - name: KAFKA_PASSWORD
        valueFrom:  # Reference secret for password
          secretKeyRef:
            name: kafka-test-creds
            key: password
```

Create the secret:

```bash
kubectl create secret generic kafka-test-creds \
  --from-literal=password='my-kafka-password'
```

## Available environment variables

The operator sets these environment variables in every Locust pod. If you don't configure Kafka, they have their default values, such as `localhost:9092` and `KAFKA_SECURITY_ENABLED=false`.

| Variable                         | Description                                                         | Example values                                                      |
| -------------------------------- | ------------------------------------------------------------------- | ------------------------------------------------------------------- |
| `KAFKA_BOOTSTRAP_SERVERS`        | Kafka broker addresses                                              | `broker1:9092,broker2:9092`                                         |
| `KAFKA_SECURITY_ENABLED`         | Whether security is enabled                                         | `true`, `false`                                                     |
| `KAFKA_SECURITY_PROTOCOL_CONFIG` | Security protocol                                                   | `PLAINTEXT`, `SASL_PLAINTEXT`, `SASL_SSL`, `SSL`                    |
| `KAFKA_SASL_MECHANISM`           | Authentication mechanism                                            | `PLAIN`, `SCRAM-SHA-256`, `SCRAM-SHA-512`                           |
| `KAFKA_USERNAME`                 | Kafka username                                                      | `kafka-user`                                                        |
| `KAFKA_PASSWORD`                 | Kafka password                                                      | `kafka-password`                                                    |
| `KAFKA_SASL_JAAS_CONFIG`         | Raw JAAS configuration string for advanced authentication scenarios | `org.apache.kafka.common.security.scram.ScramLoginModule required;` |

## Use in Locust test script

Access Kafka environment variables in your test:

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
        """Initialize Kafka producer using operator-injected config."""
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

## Verify Kafka configuration

```bash
WORKER_POD=$(kubectl get pod -l performance-test-pod-name=kafka-test-worker -o jsonpath='{.items[0].metadata.name}')

# This prints the password too
kubectl exec $WORKER_POD -- env | grep KAFKA_
```

## Troubleshoot connection issues

| Error                                                                                                | What to check                                                                                                                                                                                                                                   |
| ---------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `KafkaTimeoutError: Unable to bootstrap`, or `NoBrokersAvailable` before version 3 of `kafka-python` | First `KAFKA_BOOTSTRAP_SERVERS`, that network policies allow egress to Kafka, and that `KAFKA_SECURITY_PROTOCOL_CONFIG` matches the port of the broker. A failed login can end in this error too. Look for the cause in the log lines before it |
| `SaslAuthenticationFailedError`                                                                      | `KAFKA_USERNAME`, `KAFKA_PASSWORD` and `KAFKA_SASL_MECHANISM`                                                                                                                                                                                   |

Check network connectivity:

```bash
# Test connection from pod
kubectl exec $WORKER_POD -- python -c \
  "import socket; socket.create_connection(('kafka-broker1', 9092), 5); print('ok')"
```

## Related guides

- [Inject secrets](https://abdelrhmanhamouda.github.io/locust-k8s-operator/how-to-guides/security/inject-secrets/index.md): other ways to pass credentials to test pods
