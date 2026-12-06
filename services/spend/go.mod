module github.com/yansigit/agent-governance/services/spend

go 1.27

require (
	github.com/yansigit/agent-governance/contracts/audit v0.0.0
	github.com/yansigit/agent-governance/contracts/harness v0.0.0
	github.com/yansigit/agent-governance/contracts/spend v0.0.0
	github.com/yansigit/agent-governance/services/store v0.0.0
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.13.0 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/yansigit/agent-governance/contracts/control v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/inventory v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/policy v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/rbac v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/redact v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/registry v0.0.0 // indirect
	github.com/yansigit/agent-governance/services/audit v0.0.0 // indirect
	github.com/yansigit/agent-governance/services/policy v0.0.0 // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

replace github.com/yansigit/agent-governance/contracts/audit => ../../contracts/audit

replace github.com/yansigit/agent-governance/contracts/control => ../../contracts/control

replace github.com/yansigit/agent-governance/contracts/harness => ../../contracts/harness

replace github.com/yansigit/agent-governance/contracts/inventory => ../../contracts/inventory

replace github.com/yansigit/agent-governance/contracts/policy => ../../contracts/policy

replace github.com/yansigit/agent-governance/contracts/rbac => ../../contracts/rbac

replace github.com/yansigit/agent-governance/contracts/redact => ../../contracts/redact

replace github.com/yansigit/agent-governance/contracts/registry => ../../contracts/registry

replace github.com/yansigit/agent-governance/contracts/spend => ../../contracts/spend

replace github.com/yansigit/agent-governance/services/audit => ../audit

replace github.com/yansigit/agent-governance/services/policy => ../policy

replace github.com/yansigit/agent-governance/services/store => ../store
