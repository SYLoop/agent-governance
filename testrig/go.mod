module github.com/yansigit/agent-governance/testrig

go 1.27

require (
	github.com/jackc/pgx/v5 v5.13.0
	github.com/yansigit/agent-governance/contracts/control v0.0.0
	github.com/yansigit/agent-governance/contracts/harness v0.0.0
	github.com/yansigit/agent-governance/contracts/inventory v0.0.0
	github.com/yansigit/agent-governance/endpoint/agent v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/kr/text v0.2.0 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/rogpeppe/go-internal v1.16.0 // indirect
	github.com/yansigit/agent-governance/contracts/audit v0.0.0 // indirect
	github.com/yansigit/agent-governance/contracts/redact v0.0.0 // indirect
	github.com/yansigit/agent-governance/services/audit v0.0.0 // indirect
	github.com/yansigit/agent-governance/services/policy v0.0.0 // indirect
	golang.org/x/text v0.41.0 // indirect
)

replace github.com/yansigit/agent-governance/contracts/audit => ../contracts/audit

replace github.com/yansigit/agent-governance/contracts/control => ../contracts/control

replace github.com/yansigit/agent-governance/contracts/enrolment => ../contracts/enrolment

replace github.com/yansigit/agent-governance/contracts/harness => ../contracts/harness

replace github.com/yansigit/agent-governance/contracts/inventory => ../contracts/inventory

replace github.com/yansigit/agent-governance/contracts/redact => ../contracts/redact

replace github.com/yansigit/agent-governance/endpoint/agent => ../endpoint/agent

replace github.com/yansigit/agent-governance/services/audit => ../services/audit

replace github.com/yansigit/agent-governance/services/policy => ../services/policy
