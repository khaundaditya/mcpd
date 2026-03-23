# mcpd Helm Chart

Deploy mcpd (MCP Server Framework) to Kubernetes.

## Install

```bash
helm install mcpd deploy/helm/mcpd
```

## Configure

Override default values:

```bash
helm install mcpd deploy/helm/mcpd \
  --set replicaCount=3 \
  --set image.tag=0.1.0 \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=mcpd.example.com
```

Or use a values file:

```bash
helm install mcpd deploy/helm/mcpd -f my-values.yaml
```

## Values

See [values.yaml](values.yaml) for all configurable parameters.

### Key Parameters

| Parameter | Default | Description |
|-----------|---------|-------------|
| `replicaCount` | `1` | Number of replicas |
| `image.repository` | `ghcr.io/mcp-framework/mcpd` | Container image |
| `image.tag` | Chart appVersion | Image tag |
| `service.type` | `ClusterIP` | Service type |
| `service.port` | `8080` | Service port |
| `ingress.enabled` | `false` | Enable Ingress |
| `autoscaling.enabled` | `false` | Enable HPA |
| `resources.requests.cpu` | `100m` | CPU request |
| `resources.requests.memory` | `128Mi` | Memory request |
| `config` | (see values.yaml) | mcpd YAML config |
| `extraEnv` | `[]` | Additional env vars (for secrets) |
| `serviceMonitor.enabled` | `false` | Prometheus ServiceMonitor |
| `podDisruptionBudget.enabled` | `false` | PDB |

### Secrets

Pass secrets via environment variables using Kubernetes Secrets:

```yaml
extraEnv:
  - name: JWT_SECRET
    valueFrom:
      secretKeyRef:
        name: mcpd-secrets
        key: jwt-secret
  - name: MCPD_CRED_MY_API_TOKEN
    valueFrom:
      secretKeyRef:
        name: mcpd-secrets
        key: api-token
```

Then reference them in config:

```yaml
config:
  auth:
    enabled: true
    providers:
      - type: jwt
        jwt_secret: "${JWT_SECRET}"
```

## Uninstall

```bash
helm uninstall mcpd
```
