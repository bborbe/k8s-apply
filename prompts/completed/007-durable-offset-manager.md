---
status: completed
summary: Moved the apply consumer's offset management to Kafka consumer-group offsets via NewCommandConsumer and RunCommandConsumerTxWithOffsetManager, keeping CreateCommandConsumer pure composition, adding tests and a changelog entry.
execution_id: k8s-apply-exec-007-durable-offset-manager
dark-factory-version: v0.201.3
created: "2026-12-15T09:09:26Z"
queued: "2026-12-15T09:09:26Z"
started: "2026-12-15T09:11:40Z"
completed: "2026-12-15T09:16:32Z"
---

# fix: keep the request consumer's committed offset across pod restarts

<summary>
- The apply consumer resumes after a pod restart at the offset it last committed, not at the oldest retained offset
- After the new group has committed, a restart resumes at the last committed offset instead of replaying the whole topic (the very first start under the new group still starts at the oldest retained offset, and an abrupt kill can re-apply at most the last uncommitted command)
- A request published before a restart and not yet processed is still applied after it
- The committed offset lives in Kafka's consumer-group offsets, so it survives the pod's ephemeral local storage being wiped
- A committed offset older than the topic's retention resets to the newest offset instead of failing the consumer forever
- The local database and its data directory setting stay as they are for every other use
</summary>

<objective>
Keep the request consumer's position across pod restarts: after a restart it resumes at the last processed apply request instead of replaying the topic from the oldest retained offset. The committed position must survive the pod's ephemeral data directory being wiped, while a request published before the restart and not yet processed is still applied afterward. A committed position that has aged out of the topic's retention must reset to the newest offset rather than fail the consumer forever.
</objective>

<context>
Read `docs/dod.md` (this project's definition of done) for conventions.

Follow the coding plugin guides under `/home/node/.claude/plugins/marketplaces/coding/docs/`: `go-factory-pattern.md` (`Create*` factories are pure composition — no conditionals, no error wrapping, no inline logic), `go-mocking-guide.md` (use generated Counterfeiter fakes, never hand-write a fake), `go-error-wrapping-guide.md` (`github.com/bborbe/errors`), `go-testing-guide.md` (Ginkgo/Gomega, `DescribeTable` for tables, external test package).

Read these files before editing:

- `pkg/factory/command.go` — `CreateCommandConsumer` builds the health-checked applier and returns `cdb.RunCommandConsumerTxDefault(...)`. Today that call builds `libkafka.NewStoreOffsetManager(libkafka.NewOffsetStore(db), OffsetOldest, OffsetNewest)` (inside `cdb.RunCommandConsumerTx`, which `Default` delegates to) — the store is a BoltDB file under `/data`, and `/data` is an `emptyDir` in the deployment, so every new pod starts with an empty store and the consumer restarts at `offset(oldest)`.
- `pkg/command/command-object-executor-apply.go` — the `command` package, which already imports `apply`, `cqrs/base`, `cqrs/cdb`, `libkv`, `log`.
- `pkg/factory/command_test.go` — existing factory tests (Ginkgo/Gomega, package `factory_test`).
- `pkg/apply/schema.go` and `pkg/apply/stage.go` — `apply.SchemaID`, `apply.Stage` (underlying `string`; no `String()` method), `apply.Applier`.
- `main.go` lines around `factory.CreateCommandConsumer` — the only caller; passes `saramaClientProvider`, `syncProducer`, `db`, `stage`, `config`, `a.RepoDir`, `deploymentClient`, `a.HealthTimeout`. Do not change `main.go`.

The dependency versions in `go.mod` are `github.com/bborbe/cqrs v0.6.19` and `github.com/bborbe/kafka v1.30.6`:

- `cdb.RunCommandConsumerTxWithOffsetManager(saramaClientProvider, syncProducer, db, schemaID, batchSize, prefix, ignoreUnsupported, commandExpireDuration, trigger, commandObjectExecutors, offsetManager, options...) run.Func`
- `cdb.RunCommandConsumerTxDefault(...)` delegates to `RunCommandConsumerTx`, which calls `RunCommandConsumerTxWithOffsetManager` with `libkafka.BatchSize(1)`, `5*time.Minute`, `run.NewTrigger()`, and the local-store offset manager. Those three values must be passed explicitly when calling the `WithOffsetManager` form.
- `libkafka.NewSaramaOffsetManager(saramaClient libkafka.SaramaClient, group libkafka.Group, initalOffset libkafka.Offset, fallbackOffset libkafka.Offset) libkafka.OffsetManager`
- `libkafka.SaramaClientProvider` has `Client(ctx context.Context) (libkafka.SaramaClient, error)` and `Close() error`.
- `libkafka.WithAutoResetOffsetOutOfRange(reset bool) func(*libkafka.ConsumerOptions)` — when true, a committed offset outside the broker's retained range resets to `FallbackOffset()` and resumes instead of erroring.
- `github.com/bborbe/kafka/mocks` ships the generated fake `KafkaSaramaClientProvider` (import as `kafkamocks`).
</context>

<requirements>
1. Add a new file `pkg/command/consumer.go` with a constructor `NewCommandConsumer` that owns the runtime logic, and a `CommandConsumerGroup(stage apply.Stage) libkafka.Group` helper:

```go
// NewCommandConsumer consumes apply commands from the branch-scoped request
// topic using Kafka's committed consumer-group offsets and publishes one result
// per command.
func NewCommandConsumer(
	saramaClientProvider libkafka.SaramaClientProvider,
	syncProducer libkafka.SyncProducer,
	db libkv.DB,
	stage apply.Stage,
	prefix base.TopicPrefix,
	repoDir string,
	applier apply.Applier,
	logSamplerFactory log.SamplerFactory,
) run.Func {
	return func(ctx context.Context) error {
		saramaClient, err := saramaClientProvider.Client(ctx)
		if err != nil {
			return errors.Wrap(ctx, err, "get sarama client failed")
		}
		return cdb.RunCommandConsumerTxWithOffsetManager(
			saramaClientProvider,
			syncProducer,
			db,
			apply.SchemaID,
			libkafka.BatchSize(1),
			prefix,
			false,
			5*time.Minute,
			run.NewTrigger(),
			cdb.CommandObjectExecutorTxs{
				NewCommandObjectExecutorApply(
					stage,
					apply.NewComponentResolver(repoDir),
					applier,
					logSamplerFactory,
				),
			},
			newCommandConsumerOffsetManager(saramaClient, stage),
			libkafka.WithAutoResetOffsetOutOfRange(true),
		)(ctx)
	}
}

// CommandConsumerGroup returns the Kafka consumer group for the stage.
func CommandConsumerGroup(stage apply.Stage) libkafka.Group {
	return libkafka.Group("k8s-apply-" + string(stage))
}

// newCommandConsumerOffsetManager returns the Kafka-backed offset manager for
// the stage: the initial offset is the oldest retained offset (a pre-restart
// unprocessed request is still consumed) and the fallback is the newest.
func newCommandConsumerOffsetManager(
	saramaClient libkafka.SaramaClient,
	stage apply.Stage,
) libkafka.OffsetManager {
	return libkafka.NewSaramaOffsetManager(
		saramaClient,
		CommandConsumerGroup(stage),
		libkafka.OffsetOldest,
		libkafka.OffsetNewest,
	)
}
```

   The stage-scoped group name and `WithAutoResetOffsetOutOfRange(true)` are deliberate: the group is a new Kafka identifier that must be stable across restarts (a stage-scoped name keeps each stage's committed position distinct even if topics ever share a broker), and the auto-reset is the recovery for a committed offset that aged past the topic's retention instead of a crash loop.

2. In `pkg/factory/command.go`, change `CreateCommandConsumer` to pure composition — build the health-checked applier exactly as today, then return `command.NewCommandConsumer(saramaClientProvider, syncProducer, db, stage, config.TopicPrefix, repoDir, applier, logSamplerFactory)`. No `if`, no error wrapping, no `context`, `errors`, or `cdb` import in `pkg/factory/command.go` (the `cdb` import is unused once `RunCommandConsumerTxDefault` is gone).

3. Add tests in `pkg/command/consumer_test.go` (package `command_test`, Ginkgo/Gomega):
   - Use the generated fake `kafkamocks.KafkaSaramaClientProvider` from `github.com/bborbe/kafka/mocks` (do not hand-write a fake, do not generate a new mock). With `ClientReturns(nil, errors.New(ctx, "client failed"))`, `NewCommandConsumer(...)(ctx)` returns an error whose message contains `get sarama client failed`. Pass zero values for the non-nilable arguments (`apply.Stage("dev")`, `base.TopicPrefix("")`, `""` for `repoDir`) and `nil` for the interface arguments (`syncProducer`, `db`, `applier`, `logSamplerFactory`); none is dereferenced before the `Client` error.
   - `DescribeTable` over `CommandConsumerGroup`: `apply.StageDev` → `k8s-apply-dev`, `apply.StageSun` → `k8s-apply-sun`, `apply.StageProd` → `k8s-apply-prod`, `apply.Stage("staging")` → `k8s-apply-staging`; assert each is non-empty and matches `^[A-Za-z0-9._-]+$`.
   - Assert the offset-manager arguments are not swapped by testing the helper: `newCommandConsumerOffsetManager` is unexported, so add an internal test file `pkg/command/consumer_internal_test.go` (package `command`) that calls `newCommandConsumerOffsetManager(nil, apply.StageDev)` and asserts `InitialOffset() == libkafka.OffsetOldest` and `FallbackOffset() == libkafka.OffsetNewest`, and `CommandConsumerGroup(apply.StageDev) == libkafka.Group("k8s-apply-dev")`.

4. Do not change the `db` parameter, the HTTP server, the applier construction, or `main.go`. Apart from the files named in requirements 1, 2, 3 and 5, change no other file.

5. Add a `## Unreleased` section at the top of `CHANGELOG.md` (above `## v0.27.5`) with one bullet: `- fix: keep the apply consumer's committed offset across pod restarts by storing consumer-group offsets in Kafka instead of the pod-local BoltDB under the ephemeral /data emptyDir; a restart now resumes at the last processed offset instead of replaying from offset(oldest)`.

6. Before finishing, run `make precommit` and confirm it passes with exit code 0.
</requirements>

<constraints>
- The consumer's offset store must NOT be the local BoltDB (`libkafka.NewOffsetStore(db)`) anymore; the fix is `libkafka.NewSaramaOffsetManager` through `cdb.RunCommandConsumerTxWithOffsetManager`.
- The initial offset on a store miss stays `libkafka.OffsetOldest`; the fallback offset is `libkafka.OffsetNewest`. Do not use `OffsetNewest` as the initial offset — a request published before a restart and not yet processed must still be applied after it.
- The group name is stage-scoped: `libkafka.Group("k8s-apply-" + string(stage))`.
- Keep the consumer defaults `libkafka.BatchSize(1)`, `5*time.Minute` command expiry, `run.NewTrigger()`, and `ignoreUnsupported = false`.
- `CreateCommandConsumer` in `pkg/factory/command.go` stays pure composition (no conditionals or error wrapping).
- Do not add a PVC, a manifest change, a new CLI flag or a new env var.
- Do NOT commit — dark-factory handles git.
- Repo-relative paths only.
</constraints>

<verification>
- `make precommit` exits 0 (format, lint, tests, security checks).
- `grep -n "RunCommandConsumerTxWithOffsetManager\|NewSaramaOffsetManager\|WithAutoResetOffsetOutOfRange" pkg/command/consumer.go` shows all three, and `grep -n "RunCommandConsumerTxDefault" pkg/factory/command.go pkg/command/consumer.go` returns nothing.
- `go test ./pkg/command/... ./pkg/factory/...` passes, including the new error-path test, the group-name table test and the offset-manager argument test.
</verification>
