module github.com/yansigit/agent-governance/operator

go 1.27

require github.com/yansigit/agent-governance/ops/rollout v0.0.0

replace github.com/yansigit/agent-governance/ops/rollout => ../ops/rollout
