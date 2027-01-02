# Miniblue

Local emulator of the Azure cloud platform and Entra directory for infrastructure deployment testing and application development.

## Language

### Emulation model

**Resource provider**:
An Azure control-plane namespace that validates, defaults, and persists typed cloud resources across management scopes.
_Avoid_: Service, handler, controller

**Data plane**:
An emulated Azure wire protocol for reading and writing application data such as blobs, table entities, secrets, or model completions.
_Avoid_: Service, custom endpoint, REST backend

**Sidecar provisioner**:
A live external runtime engine, such as a relational database container, whose databases or schemas follow control-plane resource lifecycle events.
_Avoid_: Real backend, container runner, driver

**Emulator state**:
The persisted record of all emulated directory objects, control-plane resources, and in-process data-plane items.
_Avoid_: Database backend, storage service

### Identity and governance

**Directory**:
The emulated Entra tenant containing users, groups, applications, and service principals.
_Avoid_: Auth store, tenant cache

**Application**:
A client registration in the directory identified by its client identifier and credentials.
_Avoid_: Service principal, client

**Service principal**:
An enterprise identity in the directory identified by its object identifier that receives role assignments and backs managed identities.
_Avoid_: Client ID, app registration

**Scope chain**:
The ordered path of ancestor scopes from a target resource through its resource group, subscription, and management group lineage to the tenant root.
_Avoid_: Parent path, URL prefix

**Policy initiative**:
A named group of policy definitions assigned and evaluated together at a management scope.
_Avoid_: Policy bundle, rule pack

**Policy exemption**:
A scoped waiver that excludes matching resources from a policy assignment or policy initiative evaluation.
_Avoid_: Policy bypass, rule exception

**Resource lock**:
A management control at a scope that prevents deletion or modification of resources beneath that scope regardless of role permissions.
_Avoid_: Write guard, freeze flag
