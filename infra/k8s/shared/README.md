# Shared installation: several countries or organisations on one cluster

A shared installation runs many tenants (countries, or organisations such as
NGOs and licensed private security) on one Kubernetes cluster and one
CockroachDB cluster. Each tenant is a full deployment of its own:

- **Its own database and SQL user** in the shared database cluster. The user
  owns that database and can reach no other, so a query can never return
  another tenant's rows. Each tenant is backed up, exported, restored or
  deleted on its own. On a multi-region cluster, `-region` keeps a tenant's
  data in its region.
- **Its own namespace** (`nsp-<code>`) with its core-api, message broker,
  dashboard and gateway; a network policy keeps other tenants out.
- **Its own country**: map, areas, labels, national ID and privacy law follow
  its `NSP_COUNTRY`, as for a dedicated deployment.

Shared: the cluster, the database cluster (`shared/platform`), the ingress
controller, cert-manager and monitoring. Tenants exchange incidents with each
other the same way separate deployments do (signed messages between
deployments, see `docs/architecture-worldwide.md`), never through the
database.

## Setting up

```sh
# Once: the database cluster
kubectl apply -k infra/k8s/shared/platform

# Per tenant: database, user, schema and first administrator
export NSP_PLATFORM_DATABASE_URL='postgresql://root@cockroachdb-public.nsp-platform.svc.cluster.local:26257/defaultdb?sslmode=verify-full&sslrootcert=…&sslcert=…&sslkey=…'
NSP_ADMIN_PASSWORD='…' nsp-admin tenant create -code gh -country GH -host gh.nsp.example.org \
    -admin-phone +233201234567 -admin-name "Ama Mensah"

# Its Kubernetes overlay, then its secrets, then apply
nsp-admin tenant render -code gh -country GH -host gh.nsp.example.org
cp infra/k8s/shared/tenants/gh/secret.example.env infra/k8s/shared/tenants/gh/secret.env   # fill in; never commit
kubectl apply -k infra/k8s/shared/tenants/gh

# Its areas
DATABASE_URL='<the tenant URL printed by tenant create>' geo-import -country GH -all
```

`nsp-admin tenant list` lists tenants; `nsp-admin tenant remove -code gh -confirm gh`
deletes a tenant's database, its data and its user.
