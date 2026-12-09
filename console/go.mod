module github.com/yansigit/agent-governance/console

go 1.27

require (
	github.com/SYProds/agent-governance/auth v0.0.0
	github.com/jackc/pgx/v5 v5.13.0
	github.com/yansigit/agent-governance/contracts/control v0.0.0
	github.com/yansigit/agent-governance/contracts/inventory v0.0.0
	github.com/yansigit/agent-governance/contracts/rbac v0.0.0
	github.com/yansigit/agent-governance/contracts/registry v0.0.0
	github.com/yansigit/agent-governance/contracts/spend v0.0.0
	github.com/yansigit/agent-governance/endpoint/agent v0.0.0
	github.com/yansigit/agent-governance/observability v0.0.0
	github.com/yansigit/agent-governance/ops/dora v0.0.0
	github.com/yansigit/agent-governance/services/api v0.0.0
	github.com/yansigit/agent-governance/services/audit v0.0.0
	github.com/yansigit/agent-governance/services/policy v0.0.0
	github.com/yansigit/agent-governance/services/spend v0.0.0
	github.com/yansigit/agent-governance/services/store v0.0.0
	go.opentelemetry.io/otel/sdk v1.48.0
	golang.org/x/crypto v0.60.0
)

require (
	github.com/aws/aws-sdk-go-v2 v1.49.0 // indirect
	github.com/aws/aws-sdk-go-v2/config v1.33.27 // indirect
	github.com/aws/aws-sdk-go-v2/credentials v1.21.8 // indirect
	github.com/aws/aws-sdk-go-v2/feature/ec2/imds v1.20.12 // indirect
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.15 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.15 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.15 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.27 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.15 // indirect
	github.com/aws/aws-sdk-go-v2/service/signin v1.14.3 // indirect
	github.com/aws/aws-sdk-go-v2/service/sns v1.48.3 // indirect
	github.com/aws/aws-sdk-go-v2/service/sqs v1.53.3 // indirect
	github.com/aws/aws-sdk-go-v2/service/sso v1.39.8 // indirect
	github.com/aws/aws-sdk-go-v2/service/ssooidc v1.44.8 // indirect
	github.com/aws/aws-sdk-go-v2/service/sts v1.55.0 // indirect
	github.com/aws/smithy-go v1.28.11 // indirect
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/cenkalti/backoff/v7 v7.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/go-jose/go-jose/v4 v4.1.9 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.34.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/klauspost/compress v1.20.5 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/nats-io/nats.go v1.56.0 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	github.com/prometheus/client_golang v1.25.0 // indirect
	github.com/prometheus/client_model v0.6.3 // indirect
	github.com/prometheus/common v0.72.0 // indirect
	github.com/prometheus/procfs v0.22.0 // indirect
	github.com/yansigit/agent-governance/contracts/audit v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/enrolment v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/harness v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/policy v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/redact v0.0.0 // indirect
	github.com/yansigit/agent-governance/services/gateway v0.0.0 // indirect
	github.com/yansigit/agent-governance/services/messaging v0.0.0 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/contrib/bridges/otelslog v0.21.1 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc v0.24.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.48.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/log v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	go.opentelemetry.io/proto/otlp v1.11.0 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261202194610-22e8acf14972 // indirect
	google.golang.org/grpc v1.85.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/yansigit/agent-governance/contracts/audit => ../contracts/audit

replace github.com/yansigit/agent-governance/contracts/control => ../contracts/control

replace github.com/yansigit/agent-governance/contracts/enrolment => ../contracts/enrolment

replace github.com/yansigit/agent-governance/contracts/harness => ../contracts/harness

replace github.com/yansigit/agent-governance/contracts/redact => ../contracts/redact

replace github.com/yansigit/agent-governance/contracts/inventory => ../contracts/inventory

replace github.com/yansigit/agent-governance/contracts/policy => ../contracts/policy

replace github.com/yansigit/agent-governance/contracts/rbac => ../contracts/rbac

replace github.com/yansigit/agent-governance/contracts/registry => ../contracts/registry

replace github.com/yansigit/agent-governance/contracts/spend => ../contracts/spend

replace github.com/yansigit/agent-governance/services/api => ../services/api

replace github.com/yansigit/agent-governance/services/audit => ../services/audit

replace github.com/yansigit/agent-governance/services/gateway => ../services/gateway

replace github.com/yansigit/agent-governance/services/messaging => ../services/messaging

replace github.com/yansigit/agent-governance/services/policy => ../services/policy

replace github.com/yansigit/agent-governance/services/spend => ../services/spend

replace github.com/yansigit/agent-governance/services/store => ../services/store

replace github.com/yansigit/agent-governance/observability => ../observability

replace github.com/yansigit/agent-governance/ops/dora => ../ops/dora

replace github.com/yansigit/agent-governance/endpoint/agent => ../endpoint/agent

replace github.com/SYProds/agent-governance/auth => ../auth
