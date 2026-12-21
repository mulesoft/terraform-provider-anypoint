# Dynamic Omni Gateway Cluster

Creates one cluster with `anypoint_managed_omni_gateway_cluster`.

A cluster is the place an API is deployed. It has no shards until that API is created. This example does not deploy the API. Deploying sends `deployment.omniClusterId` set to this cluster's id, and does not send `targetId`.

`scaling` is omitted here. Set it only for a Runtime Fabric target. A private space or a shared space rejects it.

## Usage

```hcl
anypoint_client_id     = "your-client-id"
anypoint_client_secret = "your-client-secret"
anypoint_base_url      = "https://anypoint.mulesoft.com"
environment_id         = "your-env-id"
target_id              = "cloudhub-eu-west-1"
```

```bash
terraform init
terraform apply
```

## Import

```bash
terraform import anypoint_managed_omni_gateway_cluster.orders <environment_id>/<cluster_id>
terraform import anypoint_managed_omni_gateway_cluster.orders <organization_id>/<environment_id>/<cluster_id>
```

See `import.tf` for the Terraform 1.5 import block.
