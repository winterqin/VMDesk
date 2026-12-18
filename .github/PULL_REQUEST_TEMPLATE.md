## 变更说明 / Summary

- 

## 关联 Issue / Related Issues

- Closes #

## 验证清单 / Verification Checklist

- [ ] `cd core && go vet ./... && go test -count=1 ./...` 通过
- [ ] `cd desktop && pnpm run build:web` 通过（如涉及前端改动）
- [ ] `pwsh -NoProfile -File scripts/check-docs-guard.ps1` 通过
- [ ] 已确认无本地规则（`AGENTS.md` / `TODO.md` / `.agents/rules/`）、代理节点密码、密钥或本地实例数据被提交
- [ ] 如有行为/CLI 变更，已同步更新 `README.md`、`CHANGELOG.md` 与 `skills/vmdesk/SKILL.md`
