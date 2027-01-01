# Table storage

miniblue emulates the Azure Table Storage OData v3 JSON data plane for official Azure SDK clients such as `@azure/data-tables`.

## API endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/table/{account}/Tables` | Creates a table and returns `201`, returns `204` when `Prefer: return-no-content` is set, or returns `409 TableAlreadyExists` |
| `GET` | `/table/{account}/Tables` | Lists tables with `$filter`, `$top`, and `x-ms-continuation-NextTableName` |
| `GET` | `/table/{account}/Tables('{table}')` | Reads metadata for one table |
| `DELETE` | `/table/{account}/Tables('{table}')` | Deletes a table and returns `204` or `404 ResourceNotFound` |
| `POST` | `/table/{account}/{table}` | Inserts an entity with `ETag` and `Timestamp`, or returns `409 EntityAlreadyExists` |
| `GET` | `/table/{account}/{table}(PartitionKey='{pk}',RowKey='{rk}')` | Reads one entity with `$select`, URL-encoded keys, and doubled single-quote escaping |
| `PUT` | `/table/{account}/{table}(PartitionKey='{pk}',RowKey='{rk}')` | Replaces or upserts an entity with `If-Match` precondition checks |
| `MERGE`, `PATCH` | `/table/{account}/{table}(PartitionKey='{pk}',RowKey='{rk}')` | Merges or upserts an entity with `If-Match` precondition checks |
| `DELETE` | `/table/{account}/{table}(PartitionKey='{pk}',RowKey='{rk}')` | Deletes an entity when `If-Match` matches `*` or the current `ETag` |
| `GET` | `/table/{account}/{table}` or `/{table}()` | Queries entities with `$filter`, `$select`, `$top`, and continuation headers |

## Supported features

- OData v3 JSON metadata levels: `odata=nometadata`, `odata=minimalmetadata`, and `odata=fullmetadata`, plus `*@odata.type` annotations for `Edm.Int64`, `Edm.DateTime`, `Edm.Guid`, and `Edm.Binary`.
- Exact 64-bit integer round-trips for both `Edm.Int64` string annotations and unannotated JSON integer literals above `2^53`.
- OData `$filter` comparisons with `eq`, `ne`, `gt`, `ge`, `lt`, `le`, `and`, `or`, `not`, grouped sub-expressions, and string, boolean, numeric, `Int64`, `datetime`, and `guid` literals.
- Optimistic concurrency with weak `ETag` headers and `If-Match`.
- `SharedKey` and `SharedKeyLite` signature verification when an account has ARM-provisioned keys. Set `MINIBLUE_DISABLE_SHAREDKEY_AUTH=1` before starting the server to skip signature checks. Accounts without ARM keys accept unsigned local requests.

## Using with `@azure/data-tables`

```ts
import { TableServiceClient } from "@azure/data-tables";

const connectionString =
  "DefaultEndpointsProtocol=http;" +
  "AccountName=devstoreaccount1;" +
  "AccountKey=Eby8vdM02xNOcqFlqUwJPLlmEtlCDXJ1OUzFT50uSRZ6IFsuFq2UVErCz4I6tq/K1SZFPTOtr/KBHBeksoGMGw==;" +
  "TableEndpoint=http://127.0.0.1:4566/table/devstoreaccount1;";

const client = TableServiceClient.fromConnectionString(connectionString, {
  allowInsecureConnection: true,
});
```

## Limitations

- Entity group transactions via `$batch` multipart requests are not implemented.
- Shared access signature tokens and `?comp=acl` table access policies are not implemented.

