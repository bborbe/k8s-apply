---
status: completed
summary: Resolved each health-checked Deployment's namespace from its manifest, made DeploymentClient namespace-per-call, threaded the default namespace through the factory, and added tests plus changelog entry.
execution_id: k8s-apply-exec-008-per-component-namespace-health-check
dark-factory-version: v0.201.4
created: "2026-12-20T23:38:08Z"
queued: "2026-12-20T23:52:02Z"
started: "2026-12-20T23:54:15Z"
completed: "2026-12-21T00:00:42Z"
task: b113883b-c4ff-487c-be78-8151d8ca1584
---

# fix: resolve each checked Deployment's namespace from its manifest

<summary>
- The post-apply health check reads and restores each Deployment in the namespace its manifest declares, not in one fixed namespace
- A component whose Deployment lives outside the apply service's own namespace — `karma` in `monitoring` on sun — is checked where it actually lives
- A command-driven apply of a `monitoring`-namespace component on sun reports success instead of timing out on a Deployment the check could not see
- A Deployment whose manifest declares no namespace, or a templated one the finder cannot render, keeps using the service's configured namespace
- The resolved namespace and name are logged for every Deployment the health check checks
- Existing behaviour for components in the service's own namespace is unchanged
</summary>

<objective>
Make the post-apply health check resolve each checked Deployment's namespace from the component's own manifests instead of one fixed `NAMESPACE` setting, so a component applied on a stage whose apply service runs in a different namespace is checked where it actually lives rather than timing out with a false Failure.
</objective>

<context>
Read `docs/dod.md` (this project's definition of done) for conventions.

Follow the coding plugin guides under `/home/node/.claude/plugins/marketplaces/coding/docs/`: `go-factory-pattern.md` (`Create*` factories are pure composition), `go-mocking-guide.md` (use generated Counterfeiter fakes, never hand-write a fake), `go-error-wrapping-guide.md` (`github.com/bborbe/errors`), `go-testing-guide.md` (Ginkgo/Gomega, `DescribeTable` for tables, external test package), `go-glog-guide.md` (V0 logging rules).

Read these files before editing:

- `pkg/apply/deployment_finder.go` — `DeploymentFinder` interface (`Find(ctx, component) ([]string, error)`), `NewDeploymentFinder()`, `manifestHeader` (only `Kind` and `Metadata.Name`), and `deploymentNames` (decodes every YAML document in the component's top-level `*.yaml`; keeps `kind: Deployment`; refuses a `metadata.name` that is empty or contains `{{`; skips a manifest the yaml parser cannot read).
- `pkg/apply/health_checked_applier.go` — `NewHealthCheckedApplier(inner, finder, client, timeout, pollInterval)`; `Apply` captures `client.Images(ctx, name)` per found name, calls `inner.Apply`, waits `client.Status(ctx, name)` healthy per name, and on failure calls `restore` (`client.Images` + `client.SetImages`).
- `pkg/apply/deployment_client.go` — `DeploymentClient` interface (`Images(ctx, name)`, `Status(ctx, name)`, `SetImages(ctx, name, images)`), `NewDeploymentClient(clientset, namespace)`; `deploymentClient.get` calls `clientset.AppsV1().Deployments(d.namespace).Get(...)`, so every read and restore is scoped to the one namespace given at construction.
- `pkg/factory/command.go` — `CreateCommandConsumer(...)` builds the health-checked applier with `apply.NewDeploymentFinder()` and the passed `deploymentClient`; its only caller is `main.go`.
- `main.go` — `application.createDeploymentClient` resolves the default namespace from `a.Namespace` (`NAMESPACE` env) or `/var/run/secrets/kubernetes.io/serviceaccount/namespace` and builds `apply.NewDeploymentClient(clientset, namespace)`; `application.Run` calls `factory.CreateCommandConsumer(..., deploymentClient, a.HealthTimeout)`; the `application` struct carries `Namespace string` (`env:"NAMESPACE"`).
- `pkg/apply/deployment_finder_test.go` and `pkg/apply/health_checked_applier_test.go` — existing Ginkgo/Gomega tests and the Counterfeiter fakes in `mocks/` (`mocks/deployment-finder.go`, `mocks/deployment-client.go`).

Note: manifests are read as written, before `make` renders them. A Deployment manifest may declare a literal `namespace:` (sun's `karma/karma-deploy.yaml` declares `namespace: monitoring`) or a template (`namespace: '{{ "NAMESPACE" | env }}'`, rendered to the stage's namespace by `make`).
</context>

<requirements>
1. Extend the manifest header in `pkg/apply/deployment_finder.go` to read `metadata.namespace`, and change `DeploymentFinder.Find` to return namespace-qualified Deployment references instead of bare names — a small value type carrying `Namespace` and `Name` (e.g. `DeploymentRef`). Update `pkg/apply/health_checked_applier.go` and every caller, test and fake to the new return type, keying the pre-apply image snapshot by the namespace-qualified reference (e.g. `map[DeploymentRef]ContainerImages`) so two Deployments that share a name in different namespaces cannot collide.

2. Namespace resolution rule, applied in the finder:
   - a literal, non-empty `metadata.namespace` that contains no `{{` → that namespace;
   - an absent namespace, or one containing `{{` (a template the finder cannot render) → the configured default namespace;
   - `metadata.name` keeps today's rule: an empty name or one containing `{{` is still refused with an error.
   Give the finder the default namespace at construction (e.g. `NewDeploymentFinder(defaultNamespace string)`), and thread the resolved default from `main.go` (`a.Namespace` or the service-account namespace) through `factory.CreateCommandConsumer` (a new `defaultNamespace string` parameter) to the finder. Keep the `NAMESPACE` env as the default; do not remove it, and update its stale usage text on the `application.Namespace` field (`usage:"namespace whose Deployments the post-apply health check reads; defaults to the pod's own"`) to say it is the default namespace for Deployments whose manifest declares no literal namespace (a manifest's own `metadata.namespace` wins). The resolved default must never be empty: resolve it once (e.g. a `resolveNamespace() (string, error)` helper called from `application.Run`, with `createDeploymentClient` taking the resolved namespace; make the service-account path a parameter so `application_test.go` can cover the `NAMESPACE` override and the empty-result error), and have `NewDeploymentFinder` keep its single return value and refuse an empty default when `Find` runs (return an error from `Find` naming the empty default) — `resolveNamespace` in `main.go` is the boot-time rejection, and `factory.CreateCommandConsumer` stays error-free per `go-factory-pattern.md`.

3. Make the deployment client take the namespace per call — `Images(ctx context.Context, namespace, name string) (ContainerImages, error)`, `Status(ctx context.Context, namespace, name string) (*DeploymentStatus, error)`, `SetImages(ctx context.Context, namespace, name string, images ContainerImages) error` — instead of fixing one namespace at construction (`NewDeploymentClient(clientset kubernetes.Interface)` with no namespace parameter); every `clientset.AppsV1().Deployments(...)` call in `deploymentClient` uses the namespace argument. `HealthCheckedApplier` passes each reference's namespace through the pre-apply image capture, the health poll, and the restore. A failure message may name the Deployment as `<namespace>/<name>`. Update the now-stale doc comments: `DeploymentClient` ("reads and restores the Deployments of the stage namespace"), `NewDeploymentClient` ("scoped to one namespace"), `NewDeploymentFinder` ("only metadata.name is used"), and `main.go`'s `createDeploymentClient` comment ("the client is scoped to the pod's own namespace unless NAMESPACE overrides it").

4. Log every Deployment the health check resolves and checks, at Info level, as the contiguous token `<namespace>/<name>` — e.g. `glog.Infof("health check deployment %s/%s", ref.Namespace, ref.Name)` — emitted once per checked Deployment when `Apply` resolves the finder's references, so a healthy apply leaves the resolved namespace and name in the service log. Keep `<namespace>/<name>` contiguous (the evidence greps the log for `monitoring/karma`).

5. Tests (Ginkgo/Gomega, package `apply_test`, Counterfeiter fakes — regenerate them with `make generate` (wipes `mocks/` and runs `go generate -mod=mod ./...`) after editing the interface directives):
   - `pkg/apply/deployment_finder_test.go`: a manifest fixture whose Deployment declares a namespace other than the default resolves to that declared namespace; a manifest with no namespace, and one with a templated `namespace: '{{ "NAMESPACE" | env }}'`, resolve to the default namespace passed to the finder; a templated name is still refused; a finder constructed with an empty default refuses to find (`Find` returns an error).
   - `pkg/apply/health_checked_applier_test.go`: the finder returns a Deployment in a namespace other than the default (e.g. `monitoring/karma`); assert `client.Images`, `client.Status` and (on failure) `client.SetImages` are called with that namespace; assert the existing in-namespace behaviour is unchanged. Also add one case built with the real `apply.NewDeploymentFinder("default-ns")` over a temp manifest declaring `namespace: monitoring`, asserting `client.Images`/`Status` receive `monitoring/karma`.
   - `pkg/apply/deployment_client_test.go` (new): drive the real `deploymentClient` through a `k8s.io/client-go/kubernetes/fake` clientset (`k8s.io/client-go` is already a direct dependency). Seed a Deployment `karma` in namespace `monitoring` and a decoy Deployment `karma` in the default namespace with different container images; assert `Images(ctx, "monitoring", "karma")`, `Status(ctx, "monitoring", "karma")` and `SetImages(ctx, "monitoring", "karma", …)` read/patch the `monitoring` Deployment and leave the default-namespace decoy untouched.

6. Add a `## Unreleased` entry to `CHANGELOG.md` describing the fix.

Before finishing, re-run `<verification>` and confirm it passes; walk requirements 1–6 against the change.
</requirements>

<constraints>
- Do NOT commit — dark-factory handles git.
- Existing tests must still pass.
- Repo-relative paths only; no absolute paths.
- Do NOT change `NAMESPACE`'s meaning as the fallback default; do NOT widen RBAC.
- The health check must not silently skip a Deployment whose namespace cannot be resolved: an unresolvable namespace falls back to the configured default, never to an empty string.
</constraints>

<verification>
Run `ROOTDIR=/workspace GOFLAGS=-buildvcs=false make precommit` -- must pass.
</verification>
