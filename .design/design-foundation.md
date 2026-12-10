# Design 接入基础

当前准备阶段：`design/` 是独立 Go module，按 Projects 的单向 facade 模式构建。
具体契约、HTTP 路径和使用示例见 [design/README.md](../design/README.md)。

## 本阶段决策

1. 暂不引入 Tingly Design 依赖或假设其文档协议；只用不透明 target + JSON snapshot 作为内部边界。
2. goja 仅计算候选结果；writeback 显式提交，带基础 revision 与幂等 key，文档与回执原子持久化。
3. agent runner 使用 agentboot 原有接口；remote prompter 由宿主按请求注入，Design 不依赖根模块。
4. 基础路由可注册和生成 schema，但本阶段不挂到 Box server；也不新增前端、导航和开关。
5. 内存存储用于测试与 schema；宿主传 DataDir 后使用独立 SQLite 库，避免污染 Box 主库。

## 后续接入需对齐

- Tingly Design 的文档 ID、schema、版本语义、patch / writeback 协议。
- 当前内部快照与真实编辑器写回确认的对应关系，包含撤销、冲突呈现与失败恢复。
- 宿主路由组的鉴权、逐 target 授权、请求限流和执行隔离。
- 共享 agent service 的配置来源与关闭顺序；session / resume / env 继续由 agentboot 处理。
- 幂等回执保留期限与数据库迁移策略。

以上只定义内部基础契约。真实接入前，需结合接入分析和 Tingly Design 的最终协议核对这些边界。
