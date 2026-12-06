module github.com/yansigit/agent-governance/services/spend

go 1.27

require (
	github.com/yansigit/agent-governance/contracts/audit v0.0.0
	github.com/yansigit/agent-governance/contracts/harness v0.0.0
	github.com/yansigit/agent-governance/contracts/spend v0.0.0
	github.com/yansigit/agent-governance/services/store v0.0.0
)

replace github.com/yansigit/agent-governance/contracts/audit => ../../contracts/audit

replace github.com/yansigit/agent-governance/contracts/harness => ../../contracts/harness

replace github.com/yansigit/agent-governance/contracts/spend => ../../contracts/spend

replace github.com/yansigit/agent-governance/services/store => ../store
