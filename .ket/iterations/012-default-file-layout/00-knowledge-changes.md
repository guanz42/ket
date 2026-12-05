# 知识变更记录

> 收尾状态、处置方式（`closure.disposition`）、摘要与引用路径以 `iteration.json` 为唯一真相源；无需在此重复抄写 JSON 字段。

## 可复用发现与回写理由

- 新增 ADR-010，并将默认安装布局、Skill 加载和模板覆盖写回 `protocol-config` 与 `knowledge-lifecycle` 能力规则。

## 遗留风险与后续跟进

- fuga 可在 CLI 和 Skill 更新后单独核对项目定制，再更新配置和导航引用。
