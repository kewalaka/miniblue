# Synchronous operations and unified Azure error type

Control-plane mutations complete synchronously. Creates return `201`, replacements and patches return `200`, deletes of existing resources return `200`, and deletes of missing resources return `204`, with `properties.provisioningState` set to `Succeeded` and `X-Go-Azure-Sdk-Skip-Polling-Delay: true` set on responses so `azurerm`, `azapi`, and Azure SDK pollers finish immediately. All control-plane failures use a single `azerr.Error` type that carries HTTP status, `code`, scope-aware `message`, optional `target`, and optional `details`, while unexpected Go errors log and return `500 InternalServerError`.

## Considered options

- **Simulated `202 Accepted` long-running operation pollers.** Rejected because Azure SDKs and Terraform providers accept synchronous terminal responses directly, and fake operation status routes add state and test latency without exercising application logic.
