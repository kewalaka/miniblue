> Builds on the work of [moabukar](https://github.com/moabukar) and [lonegunmanb](https://github.com/lonegunmanb).

<p align="center">
  <img src="assets/logo.svg" alt="miniblue" width="120" />
</p>

<h1 align="center">miniblue</h1>

<p align="center"><strong>The free, open-source Azure emulator. Develop and test your Azure apps locally.</strong></p>

<p align="center">
  <a href="https://golang.org"><img src="https://img.shields.io/badge/go-1.26+-blue.svg" alt="Go Version"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License"></a>
  <a href="https://github.com/kewalaka/miniblue/actions/workflows/ci.yml"><img src="https://github.com/kewalaka/miniblue/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://hub.docker.com/r/kewalaka/miniblue"><img src="https://img.shields.io/badge/docker-kewalaka%2Fminiblue-blue?logo=docker" alt="Docker"></a>
  <a href="https://miniblue.kewalaka.nz"><img src="https://img.shields.io/badge/docs-miniblue.kewalaka.nz-blue" alt="Docs"></a>
</p>

<p align="center">Run local Azure services from one binary without an Azure account.</p>

> **Disclaimer:** miniblue is an independent open-source project. It is not affiliated with, endorsed by, or associated with Microsoft or Azure.

---

## Quick start

```bash
# Homebrew
brew tap kewalaka/tap && brew install miniblue

# Or Docker
docker run -p 4566:4566 -p 443:4567 -p 4567:4567 kewalaka/miniblue:latest
```

Then interact with it:

```bash
azlocal health
azlocal group create --name myRG --location eastus
azlocal keyvault secret set --vault myvault --name db-pass --value secret123
azlocal storage blob upload --account myacct --container data --name file.txt --data "Hello!"
```

No Azure account or credentials are needed.

## What it does

miniblue emulates 32 Azure services behind a single port. It works with Terraform, Pulumi, Azure SDKs, and curl.

| Service | Service | Service |
|---------|---------|---------|
| Resource Groups | Blob Storage | Table Storage |
| Queue Storage | Key Vault | Cosmos DB |
| Service Bus | Azure Functions | Virtual Networks |
| DNS Zones | Container Registry | Event Grid |
| App Configuration | Managed Identity | DB for PostgreSQL |
| DB for MySQL | Azure SQL Database | Azure Cache for Redis |
| Container Instances | Kubernetes Service (AKS) | Public IP Addresses |
| Network Security Groups | Network Interfaces | Load Balancer |
| Application Gateway | Storage Accounts | Virtual Machines |
| Managed Disks | User-Assigned Identities | RBAC |

## How it compares

| | LocalStack (AWS) | MiniStack (AWS) | Azurite (Azure) | miniblue |
|---|---|---|---|---|
| Services | 80+ | 36 | 3 (storage only) | **32** |
| Docker image | ~1GB | ~200MB | ~300MB | **~8MB** |
| Startup | ~10s | ~5s | ~3s | **<1s** |
| Real backends | DynamoDB Local | RDS, S3, SQS | No | **Postgres, Redis, Docker** |
| Terraform | Yes | Yes | No | **Yes** |
| License | BSL | MIT | MIT | MIT |

## Terraform

https://github.com/user-attachments/assets/eea72535-6eb7-419d-9f9c-6f42b80d5efc

```bash
bash scripts/trust-cert.sh  # one-time cert trust
```

```hcl
provider "azurerm" {
  features {}
  metadata_host                   = "localhost:4567"
  resource_provider_registrations = "none"
  subscription_id                 = "00000000-0000-0000-0000-000000000000"
  tenant_id                       = "00000000-0000-0000-0000-000000000001"
  client_id                       = "miniblue"
  client_secret                   = "miniblue"
}
```

This configuration targets azurerm v4 and v5 (CI runs 5.10.0). The `skip_provider_registration` argument was removed in v4. See [examples/terraform/](examples/terraform/) for full examples, including three-tier, serverless, and microservices scenarios. Go on Windows ignores `SSL_CERT_FILE`, so run Terraform from WSL2 or Linux, or import the certificate into the Windows certificate store.

## Real backends (optional)

| Feature | Environment variable |
|---------|----------------------|
| Real PostgreSQL databases | `POSTGRES_URL=postgres://user:pass@host:5432/db` |
| Real Redis connectivity | `REDIS_URL=redis://host:6379` |
| Real Docker containers (ACI) | Docker daemon running |
| Real k3s cluster per AKS resource | `AKS_BACKEND=k3s` (Docker daemon required) |

Real backends shell out to the host Docker daemon. The default `kewalaka/miniblue:latest` image is `FROM scratch` and has no Docker CLI, so use the binary install (Homebrew or the releases page) or the `full` Docker target, which includes it:

```bash
docker build --target=full -t miniblue:full .
docker run -v /var/run/docker.sock:/var/run/docker.sock \
  -p 4566:4566 -p 443:4567 -p 4567:4567 \
  -e AKS_BACKEND=k3s miniblue:full
```

miniblue stops and removes its k3s containers on graceful shutdown (`SIGTERM`, `SIGINT`, or `docker stop`). The next startup removes any leftover containers from a forced kill.

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `PORT` | `4566` | HTTP port |
| `TLS_PORT` | `4567` | HTTPS port |
| `LOG_LEVEL` | `info` | debug, info, warn, error |
| `MINIBLUE_STATE_FILE` | `~/.miniblue/state.json` | File path for atomic Emulator state persistence (`/data/state.json` in Docker) |
| `LOCAL_AZURE_CERT_DIR` | `~/.miniblue` | Directory for generated TLS certificate and key |

See the full configuration reference in the [docs](https://miniblue.kewalaka.nz/getting-started/configuration/).

## Documentation

Full documentation is at [miniblue.kewalaka.nz](https://miniblue.kewalaka.nz):

- [Installation](https://miniblue.kewalaka.nz/getting-started/installation/) (Homebrew, Docker, binary, Helm)
- [Quick Start](https://miniblue.kewalaka.nz/getting-started/quickstart/)
- [Terraform Guide](https://miniblue.kewalaka.nz/guides/terraform/)
- [Pulumi Guide](https://miniblue.kewalaka.nz/guides/pulumi/)
- [SDK Guide](https://miniblue.kewalaka.nz/guides/sdk/) (Python, Go, JavaScript)
- [CLI Reference](https://miniblue.kewalaka.nz/guides/azure-cli/)
- [API Parity Matrix](https://miniblue.kewalaka.nz/services/parity/)
- [Architecture](https://miniblue.kewalaka.nz/architecture/overview/)

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Each service is its own Go package under `internal/services/`.

## Contact

If miniblue is useful to you, get in touch, and let me know if you'd be interested in sponsoring further development.

## License

MIT. See [LICENSE](LICENSE).
