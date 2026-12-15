module github.com/SYProds/agent-governance/endpoint/agent

go 1.27

require (
	github.com/SYProds/agent-governance/contracts/audit v0.0.0
	github.com/SYProds/agent-governance/contracts/control v0.0.0
	github.com/SYProds/agent-governance/contracts/enrolment v0.0.0
	github.com/SYProds/agent-governance/contracts/harness v0.0.0
	github.com/SYProds/agent-governance/contracts/inventory v0.0.0
	github.com/SYProds/agent-governance/contracts/redact v0.0.0
	github.com/SYProds/agent-governance/observability v0.0.0
	github.com/SYProds/agent-governance/services/audit v0.0.0
	github.com/SYProds/agent-governance/services/policy v0.0.0
	github.com/pelletier/go-toml/v2 v2.4.3
	go.opentelemetry.io/otel v1.48.0
	go.opentelemetry.io/otel/trace v1.48.0
	golang.org/x/oauth2 v0.37.0
	modernc.org/sqlite v1.64.0
)

require (
	github.com/cenkalti/backoff/v7 v7.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.34.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/contrib/bridges/otelslog v0.21.1 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc v0.24.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/log v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.48.0 // indirect
	go.opentelemetry.io/proto/otlp v1.11.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/grpc v1.85.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

replace github.com/SYProds/agent-governance/contracts/audit => ../../contracts/audit

replace github.com/SYProds/agent-governance/contracts/control => ../../contracts/control

replace github.com/SYProds/agent-governance/contracts/enrolment => ../../contracts/enrolment

replace github.com/SYProds/agent-governance/contracts/harness => ../../contracts/harness

replace github.com/SYProds/agent-governance/contracts/inventory => ../../contracts/inventory

replace github.com/SYProds/agent-governance/contracts/redact => ../../contracts/redact

replace github.com/SYProds/agent-governance/services/audit => ../../services/audit

replace github.com/SYProds/agent-governance/services/policy => ../../services/policy

replace github.com/SYProds/agent-governance/observability => ../../observability
