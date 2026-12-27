# Relations between repositories

Status: input for the phase after the single-repository phase. Nothing here is built yet.

Each row names a kind of relation, the key that joins both sides and one public example. Links are pinned to commits of 2026-12-27; both files were fetched and the line was found by its text. That proves that both sides exist, not yet that they belong together at run time: this check is the first step of the phase.

## What LeanKG does today

Calls are resolved inside one repository. Checked on two invented Go repositories: asked in the consumer, the callees of a function that calls the other repository are reported as "0, complete". That is wrong and is to be fixed in the current phase: a call that leaves the repository must be listed as such.

## Code used directly

| # | Relation | Joined by | Uses it | Provides it |
| --- | --- | --- | --- | --- |
| 1 | Library function | import and call | [golang/tools mod.go:76](https://github.com/golang/tools/blob/505531a880/gopls/internal/cache/mod.go#L76) | [golang/mod rule.go:254](https://github.com/golang/mod/blob/f7327ef012/modfile/rule.go#L254) |
| 2 | Standard library | import and call | [golang/tools parse.go:57](https://github.com/golang/tools/blob/505531a880/gopls/internal/cache/parsego/parse.go#L57) | [golang/go interface.go:84](https://github.com/golang/go/blob/9affd0ffed/src/go/parser/interface.go#L84) |
| 3 | Interface of another repository implemented | method set of a type | [go-sql-driver/mysql driver.go:96](https://github.com/go-sql-driver/mysql/blob/ecd0b6f093/driver.go#L96) | [golang/go driver.go:86](https://github.com/golang/go/blob/9affd0ffed/src/database/sql/driver/driver.go#L86) |
| 4 | Import for registration by name | the registered string | [go-gorm/mysql mysql.go:13](https://github.com/go-gorm/mysql/blob/90fd5b3652/mysql.go#L13) | [go-sql-driver/mysql driver.go:96](https://github.com/go-sql-driver/mysql/blob/ecd0b6f093/driver.go#L96) |
| 5 | Framework that calls your code | annotation or decorator | [spring-projects/spring-petclinic OwnerController.java:72](https://github.com/spring-projects/spring-petclinic/blob/3be767b4d6/src/main/java/org/springframework/samples/petclinic/owner/OwnerController.java#L72) | [spring-projects/spring-framework GetMapping.java:42](https://github.com/spring-projects/spring-framework/blob/e10abffd43/spring-web/src/main/java/org/springframework/web/bind/annotation/GetMapping.java#L42) |
| 6 | Copied or vendored source | path and content | [golang/go httplex.go:196](https://github.com/golang/go/blob/9affd0ffed/src/vendor/golang.org/x/net/http/httpguts/httplex.go#L196) | [golang/net httplex.go:196](https://github.com/golang/net/blob/75aa760ea8/http/httpguts/httplex.go#L196) |
| 7 | Mirror published from a larger repository | directory map | [kubernetes/client-go clientset.go:500](https://github.com/kubernetes/client-go/blob/cd977426cd/kubernetes/clientset.go#L500) | [kubernetes/kubernetes clientset.go:500](https://github.com/kubernetes/kubernetes/blob/83ac48fc3a/staging/src/k8s.io/client-go/kubernetes/clientset.go#L500) |
| 8 | Native code or WebAssembly | file name | [anomalyco/opencode parsers-config.ts:73](https://github.com/anomalyco/opencode/blob/508d36bd73/packages/tui/src/parsers-config.ts#L73) | [tree-sitter/tree-sitter-bash grammar.js:49](https://github.com/tree-sitter/tree-sitter-bash/blob/a06c2e4415/grammar.js#L49) |

## Plugins and extensions

| # | Relation | Joined by | Uses it | Provides it |
| --- | --- | --- | --- | --- |
| 9 | Plugin loaded by a host | manifest and exported object | [grafana/clock-panel module.ts:1](https://github.com/grafana/clock-panel/blob/47248313fc/src/module.ts#L1) | [grafana/grafana PanelPlugin.ts:209](https://github.com/grafana/grafana/blob/135da22061/packages/grafana-data/src/panel/PanelPlugin.ts#L209) |
| 10 | Plugin as its own process over gRPC | plugin protocol | [hashicorp/terraform grpc_provider.go:747](https://github.com/hashicorp/terraform/blob/ff79b3b490/internal/plugin/grpc_provider.go#L747) | [hashicorp/terraform-provider-aws main.go:12](https://github.com/hashicorp/terraform-provider-aws/blob/1666bf4cdc/main.go#L12) |
| 11 | Editor extension | command identifier | [golang/vscode-go goMain.ts:68](https://github.com/golang/vscode-go/blob/909aa7c4b7/extension/src/goMain.ts#L68) | [microsoft/vscode vscode.d.ts:10990](https://github.com/microsoft/vscode/blob/dc8a5bd88b/src/vscode-dts/vscode.d.ts#L10990) |
| 12 | Program started as a plugin | program name, environment | [containernetworking/cni exec.go:1](https://github.com/containernetworking/cni/blob/42e11794c0/pkg/invoke/exec.go#L1) | [containernetworking/plugins bridge.go:559](https://github.com/containernetworking/plugins/blob/ffc90356ec/plugins/main/bridge/bridge.go#L559) |

## Calls over a connection

| # | Relation | Joined by | Uses it | Provides it |
| --- | --- | --- | --- | --- |
| 13 | HTTP REST (one repository; a pair of two is still to be found) | method and path | [moby/moby container_list.go:57](https://github.com/moby/moby/blob/02a6a83296/client/container_list.go#L57) | [moby/moby container.go:31](https://github.com/moby/moby/blob/02a6a83296/daemon/server/router/container/container.go#L31) |
| 14 | HTTP through a client library | client method, then path | [docker/cli list.go:71](https://github.com/docker/cli/blob/ede7277a05/cli/command/container/list.go#L71) | [moby/moby container_list.go:57](https://github.com/moby/moby/blob/02a6a83296/client/container_list.go#L57) |
| 15 | Client generated from OpenAPI (versions of both sides to be checked) | path | [anomalyco/opencode-sdk-go session.go:47](https://github.com/anomalyco/opencode-sdk-go/blob/1f8f6faf2b/session.go#L47) | [anomalyco/opencode agent.ts:10](https://github.com/anomalyco/opencode/blob/508d36bd73/packages/protocol/src/groups/agent.ts#L10) |
| 16 | gRPC and Protocol Buffers | service and method | [kubernetes/kubernetes remote_runtime.go:309](https://github.com/kubernetes/kubernetes/blob/83ac48fc3a/staging/src/k8s.io/cri-client/pkg/remote_runtime.go#L309) | [containerd/containerd sandbox_run.go:53](https://github.com/containerd/containerd/blob/574e99f712/internal/cri/server/sandbox_run.go#L53) |
| 17 | GraphQL | type and field | [saleor/saleor-dashboard queries.ts:4](https://github.com/saleor/saleor-dashboard/blob/8c99bf172c/src/products/queries.ts#L4) | [saleor/saleor schema.py:242](https://github.com/saleor/saleor/blob/30e96205b5/saleor/graphql/product/schema.py#L242) |
| 18 | WebSocket | message type string | [home-assistant/frontend area_registry.ts:48](https://github.com/home-assistant/frontend/blob/d4e8337112/src/data/area/area_registry.ts#L48) | [home-assistant/core area_registry.py:24](https://github.com/home-assistant/core/blob/68bd2e3141/homeassistant/components/config/area_registry.py#L24) |
| 19 | Unix socket | socket path | [docker/cli client_unix.go:13](https://github.com/docker/cli/blob/ede7277a05/vendor/github.com/moby/moby/client/client_unix.go#L13) | [moby/moby listeners_linux.go:35](https://github.com/moby/moby/blob/02a6a83296/daemon/listeners/listeners_linux.go#L35) |
| 20 | JSON-RPC over stdin and stdout (LSP, MCP) | method name | [golang/vscode-go goLanguageServer.ts:28](https://github.com/golang/vscode-go/blob/909aa7c4b7/extension/src/language/goLanguageServer.ts#L28) | [golang/tools definition.go:22](https://github.com/golang/tools/blob/505531a880/gopls/internal/server/definition.go#L22) |
| 21 | Command line program | program name and flags | [anomalyco/opencode ripgrep.ts:235](https://github.com/anomalyco/opencode/blob/508d36bd73/packages/core/src/ripgrep.ts#L235) | [BurntSushi/ripgrep defs.rs:2142](https://github.com/BurntSushi/ripgrep/blob/496a9db8af/crates/core/flags/defs.rs#L2142) |

## Messages and events

| # | Relation | Joined by | Uses it | Provides it |
| --- | --- | --- | --- | --- |
| 22 | Message queue (Kafka) | topic name | [getsentry/relay config.rs:131](https://github.com/getsentry/relay/blob/2fade7c982/relay-kafka/src/config.rs#L131) | [getsentry/sentry kafka_definition.py:30](https://github.com/getsentry/sentry/blob/118ddbaa18/src/sentry/conf/types/kafka_definition.py#L30) |
| 23 | Message schema | topic and schema file | [getsentry/sentry kafka_definition.py:30](https://github.com/getsentry/sentry/blob/118ddbaa18/src/sentry/conf/types/kafka_definition.py#L30) | [getsentry/sentry-kafka-schemas ingest-events.yaml:8](https://github.com/getsentry/sentry-kafka-schemas/blob/36fb327a90/topics/ingest-events.yaml#L8) |
| 24 | Webhook | event header and payload | [woodpecker-ci/woodpecker parse.go:31](https://github.com/woodpecker-ci/woodpecker/blob/79208a585d/server/forge/gitea/parse.go#L31) | [go-gitea/gitea deliver.go:130](https://github.com/go-gitea/gitea/blob/dea644e018/services/webhook/deliver.go#L130) |

## Shared names, build and deployment

| # | Relation | Joined by | Uses it | Provides it |
| --- | --- | --- | --- | --- |
| 25 | Metric name in an alert | metric string | [kubernetes-monitoring/kubernetes-mixin apps_alerts.libsonnet:74](https://github.com/kubernetes-monitoring/kubernetes-mixin/blob/1fa0a469b5/alerts/apps_alerts.libsonnet#L74) | [kubernetes/kube-state-metrics pod.go:1532](https://github.com/kubernetes/kube-state-metrics/blob/eaa383f9b4/internal/store/pod.go#L1532) |
| 26 | Kubernetes resource type | group, version, kind | [cert-manager/cert-manager servicemonitor.yaml:5](https://github.com/cert-manager/cert-manager/blob/3996c414ba/deploy/charts/cert-manager/templates/servicemonitor.yaml#L5) | [prometheus-operator/prometheus-operator servicemonitor_types.go:49](https://github.com/prometheus-operator/prometheus-operator/blob/d3a60d0e1c/pkg/apis/monitoring/v1/servicemonitor_types.go#L49) |
| 27 | Environment variable | variable name | [open-telemetry/opentelemetry-go envconfig.go:26](https://github.com/open-telemetry/opentelemetry-go/blob/a8467500ce/exporters/otlp/otlptrace/otlptracegrpc/internal/otlpconfig/envconfig.go#L26) | [open-telemetry/opentelemetry-specification exporter.md:26](https://github.com/open-telemetry/opentelemetry-specification/blob/0600e6cfbf/specification/protocol/exporter.md#L26) |
| 28 | JSON schema | schema address | [SchemaStore/schemastore catalog.json:4764](https://github.com/SchemaStore/schemastore/blob/8fcc218aed/src/api/json/catalog.json#L4764) | [golangci/golangci-lint golangci.jsonschema.json:2](https://github.com/golangci/golangci-lint/blob/a37ed4eea9/jsonschema/golangci.jsonschema.json#L2) |
| 29 | Build plugin (Gradle) | plugin identifier | [android/nowinandroid HiltConventionPlugin.kt:30](https://github.com/android/nowinandroid/blob/2982e63cb6/build-logic/convention/src/main/kotlin/HiltConventionPlugin.kt#L30) | [google/dagger HiltGradlePlugin.kt:81](https://github.com/google/dagger/blob/6d328d76a9/java/dagger/hilt/android/plugin/main/src/main/kotlin/dagger/hilt/android/plugin/HiltGradlePlugin.kt#L81) |
| 30 | Helm chart to program flags | image and flag | [argoproj/argo-helm deployment.yaml:75](https://github.com/argoproj/argo-helm/blob/83cd425b64/charts/argo-cd/templates/argocd-server/deployment.yaml#L75) | [argoproj/argo-cd argocd_server.go:328](https://github.com/argoproj/argo-cd/blob/2102928e12/cmd/argocd-server/commands/argocd_server.go#L328) |
| 31 | CI action | action name and inputs | [anomalyco/opencode action.yml:45](https://github.com/anomalyco/opencode/blob/508d36bd73/.github/actions/setup-bun/action.yml#L45) | [oven-sh/setup-bun action.yml:10](https://github.com/oven-sh/setup-bun/blob/0c5077e514/action.yml#L10) |

## Kinds without a checked pair yet

- Server-sent events; AMQP, NATS or Redis queues; scheduled jobs.
- One database, table or cache key used by two repositories; object storage paths.
- Sign-in between services (OAuth, OpenID Connect).
- User interface: shared components, micro frontends, `postMessage` between frames.
- Mobile: Android intents, content providers and AIDL; iOS packages, URL schemes and app extensions; Flutter platform channels.
- NestJS: modules from another package, microservice message patterns.
- Git submodules, container base images, reusable workflows, Terraform modules.
- Weak links: error codes, feature flags, analytics event names, files that change together.

## Test for the next phase

1. Three pairs for each kind (easy, medium, hard), both repositories pinned, with the true list of places on both sides.
2. Questions: who in repository B uses this function, endpoint, topic or metric of repository A; what breaks in B when it changes; where does this call end.
3. Report for each kind: places found, wrong places, and whether an unresolved link is stated openly.
4. Order: library calls, gRPC, HTTP and queues first; weak links last.
