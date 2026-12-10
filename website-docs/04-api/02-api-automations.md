# 接口参考：站内通知

已登录用户可以查询和管理自己的站内通知。定时智能体任务接口已下线。

## 站内通知 {#notifications}

| 方法与路径 | 用途 |
| --- | --- |
| `GET /api/v1/notifications` | 查询本人通知 |
| `POST /api/v1/notifications/read` | 标记已读，请求 `{"ids":["..."]}` |
| `DELETE /api/v1/notifications/read` | 清理已读通知 |

例如，客户端请求 `GET /api/v1/notifications?unread=true` 查询未读通知，再将选中的通知标识传入 `POST /api/v1/notifications/read`。再次查询未读列表时，已标记的通知会从结果中移除。
