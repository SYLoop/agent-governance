module github.com/yansigit/agent-governance/console

go 1.27

require (
	github.com/jackc/pgx/v5 v5.13.0
	github.com/yansigit/agent-governance/contracts/control v0.0.0
	github.com/yansigit/agent-governance/contracts/inventory v0.0.0
	github.com/yansigit/agent-governance/contracts/rbac v0.0.0
	github.com/yansigit/agent-governance/contracts/registry v0.0.0
	github.com/yansigit/agent-governance/contracts/spend v0.0.0
	github.com/yansigit/agent-governance/services/api v0.0.0
	github.com/yansigit/agent-governance/services/audit v0.0.0
	github.com/yansigit/agent-governance/services/policy v0.0.0
	github.com/yansigit/agent-governance/services/spend v0.0.0
	github.com/yansigit/agent-governance/services/store v0.0.0
	golang.org/x/crypto v0.60.0
)

require (
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/klauspost/compress v1.20.5 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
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
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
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

replace github.com/yansigit/agent-governance/services/policy => ../services/policy

replace github.com/yansigit/agent-governance/services/spend => ../services/spend

replace github.com/yansigit/agent-governance/services/store => ../services/store
