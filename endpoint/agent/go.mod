module github.com/yansigit/agent-governance/endpoint/agent

go 1.27

require (
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/yansigit/agent-governance/contracts/audit v0.0.0
	github.com/yansigit/agent-governance/contracts/control v0.0.0
	github.com/yansigit/agent-governance/contracts/enrolment v0.0.0
	github.com/yansigit/agent-governance/contracts/harness v0.0.0
	github.com/yansigit/agent-governance/contracts/inventory v0.0.0
	github.com/yansigit/agent-governance/contracts/redact v0.0.0
	github.com/yansigit/agent-governance/services/audit v0.0.0
	github.com/yansigit/agent-governance/services/policy v0.0.0
)

replace github.com/yansigit/agent-governance/contracts/audit => ../../contracts/audit

replace github.com/yansigit/agent-governance/contracts/control => ../../contracts/control

replace github.com/yansigit/agent-governance/contracts/enrolment => ../../contracts/enrolment

replace github.com/yansigit/agent-governance/contracts/harness => ../../contracts/harness

replace github.com/yansigit/agent-governance/contracts/inventory => ../../contracts/inventory

replace github.com/yansigit/agent-governance/contracts/redact => ../../contracts/redact

replace github.com/yansigit/agent-governance/services/audit => ../../services/audit

replace github.com/yansigit/agent-governance/services/policy => ../../services/policy
