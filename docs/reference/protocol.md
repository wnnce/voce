# Voce 实时接入协议 (Real-time Integration Protocol)

本文档定义了 Voce 语音交互系统的会话管理流程与实时双向流传输标准。

> [!NOTE]
> **透明适配**：会话管理 REST API 在 **单机模式** 与 **网关模式** 下保持一致。网关模式代理 WebSocket 实时双向流；gRPC 实时流当前直接连接 Voce Machine，不经过 Gateway。

---

## 1. REST API 通用规范 (Common API Standards)

Voce 的管理接口（如会话创建、状态查询）遵循标准的 RESTful 风格，并使用统一的响应体封装。服务启动后自动提供基于 Huma v2 生成的 OpenAPI 3.1 规范与交互文档（Standalone 与 Gateway 均支持）：

- `GET /docs`：交互式文档页面（Scalar UI）
- `GET /openapi.json`：OpenAPI 3.1 JSON 规范
- `GET /openapi.yaml`：OpenAPI 3.1 YAML 规范
- `GET /schemas/{name}.json`：独立 JSON Schema 定义

### 1.1 响应报文格式 (JSON Structure)

所有 HTTP 接口均返回如下结构的 JSON：

```json
{
  "code": 200,          // 业务状态码，通常与 HTTP 状态码保持一致
  "message": "ok",      // 错误提示或成功消息
  "timestamp": 1711610000, // 服务端处理请求的毫秒级时间戳
  "data": { ... }       // 业务负载数据 (T)
}
```

### 1.2 状态码约定 (HTTP Status Codes)

Voce 遵循 HTTP 协议状态码规范：

- **200 OK**: 请求成功。
- **400 Bad Request**: 参数校验失败或 JSON 格式错误。
- **401 Unauthorized**: API KEY 或验证令牌无效。
- **404 Not Found**: 资源（如 SessionID）不存在。
- **500 Internal Server Error**: 系统内部插件处理异常。

---

## 2. 会话生命周期与续期 (Session Lifecycle & Renewal)

Voce 遵循 **“先控制，后数据”** 的原则。所有的长连接流必须关联一个已存在的会话 (Session)。

### 2.1 创建会话 (Handshake / Create Session)

- **方法**: `POST`
- **路径**: `/sessions`
- **请求体 (Request)**:
  ```json
  {
    "name": "workflow_name", // 工作流的 name 字段（不是 id）
    "session_id": "optional", // 可选，由调用方指定
    "properties": {
      // 动态配置注入，可覆盖节点默认参数
      "deepgram_asr": { "language": "zh-CN" }
    }
  }
  ```
- **响应 (Response)**: `{ "code": 200, "data": { "session_id": "..." } }`

### 2.2 会话续期 (Session Renewal)

Voce 的会话有 **空闲超时机制 (默认 1 分钟)**。

- **长连接期间**:
  - **WebSocket**: 客户端必须定期发送标准 WebSocket **Ping** 帧，服务端收到后会更新该会话的活跃时间。
  - **gRPC**: 流连接建立后，服务端会根据流状态自动维护活跃情况，**无需手动发送心跳请求**。
- **断开连接后**: 如果长连接因网络等原因断开，客户端必须通过 HTTP 接口手动续期以防止会话被销毁：
  - **方法**: `POST`
  - **路径**: `/sessions/renew/{session_id}`
  - **说明**: 成功调用后，会话的生命周期将重置。

---

## 3. 传输协议定义

Voce 支持 **WebSocket** 与 **gRPC** 两种流式连接。

### 3.1 方案 A：WebSocket (Binary Custom Packet)

基于自定义字节流封包，固定头部长度 **8 字节**。

#### **数据报头部结构 (Packet Header)**

| 字段 (Field)      | 长度 (Len) | 说明 (Description)                            |
| :---------------- | :--------- | :-------------------------------------------- |
| **Magic1 (0x56)** | 1B         | 固定字符 'V'                                  |
| **Magic2 (0x43)** | 1B         | 固定字符 'C'                                  |
| **Type**          | 1B         | 包类型 (Audio: 0x01, Text: 0x03, Close: 0x04) |
| **Encode**        | 1B         | 载荷编码 (Raw/Binary: 0x00, JSON: 0x01)       |
| **Size**          | 4B         | Payload 长度 (BigEndian Uint32)               |
| **Payload**       | N B        | 实际业务数据 (长度由 Size 决定)               |

### 3.2 方案 B：gRPC (Bidirectional Streaming)

- **服务定义**: `api/voce/v1/voce.proto`
- **连接元数据 (Metadata)**: 连接建立时，客户端必须在 Context Metadata 中携带 `session_id: <ID>`。

### 3.3 Agora RTC 接入

单机模式支持通过 Agora 频道接入：音频走 RTC 双向传输，字幕、打断、语音事件等非音频包走 RTM。

`POST /agora/{id}` 为已创建的 session 申请凭证：

| 字段 | 说明 |
| --- | --- |
| `app_id` | Agora App ID |
| `channel` | 频道名，服务端由 session key 派生 |
| `uid` | 客户端账号，服务端签发，客户端必须使用该值入会 |
| `rtc_token` | 加入 RTC 频道的 token |
| `rtm_token` | 登录 RTM 的 token |
| `expire_at` | 凭证过期时间（Unix 秒） |

- 非音频包以 base64 编码的 Packet 发布到 RTM topic `events`，会话结束时下发 `TypeClose`；
- 重复请求返回同一份凭证（幂等）；同一 session 已有连接时返回 409；
- 需要顶层 `agora.app_id` / `agora.certificate` 配置，未配置时不注册该路由；
- RTC 只在 standalone 装配，gateway 不代理该端点。

详见 [Agora RTC 接入设计](../designs/03-agora-rtc/design.md)。

### 3.4 WebRTC 接入

单机模式可通过 WebRTC 端点为已创建的 Session 建立低延迟媒体连接。WebRTC 媒体与 DataChannel 传输层由 Pion 统一管理，信令层通过可插拔的 `Provider` 抽象支持多服务商（如火山引擎 WTN 与 Cloudflare Calls）的动态注册与按需路由。

详见 [WebRTC 接入设计](../designs/06-webrtc-transport/design.md)。

#### 3.4.1 查询可用 Provider 列表

客户端可调用此端点发现当前服务已启用的 WebRTC 提供商与默认提供商：

```http
GET /webrtc/providers
```

响应示例：

```json
{
  "code": 200,
  "message": "ok",
  "data": {
    "default": "wtn",
    "providers": [
      {
        "name": "wtn",
        "label": "Volcengine WTN",
        "description": "火山引擎 WebRTC 传输网络"
      },
      {
        "name": "cloudflare",
        "label": "Cloudflare Calls",
        "description": "Cloudflare 全球 Anycast 边缘 WebRTC"
      }
    ]
  }
}
```

#### 3.4.2 建立媒体连接 (Attach)

向会话附加 WebRTC 媒体链路，支持以下方式指定所用的提供商（优先级从高到低）：
1. URL 路径参数：`POST /webrtc/{session_id}/{provider}`（如 `/webrtc/sess-123/cloudflare`）
2. URL 查询参数：`POST /webrtc/{session_id}?provider=cloudflare`
3. JSON 请求体：`POST /webrtc/{session_id}`，Body 为 `{"provider": "cloudflare"}`
4. 缺省回退：使用配置项 `webrtc.default` 指定的默认 Provider。

请求格式：
```http
POST /webrtc/{session_id}
POST /webrtc/{session_id}/{provider}
Content-Type: application/json

{
  "provider": "wtn"
}
```

响应示例（WTN）：
```json
{
  "code": 200,
  "message": "ok",
  "data": {
    "app_id": "66a8...",
    "token": "eyJh...",
    "pub_stream_id": "voce-sess-pub",
    "sub_stream_id": "voce-sess-sub",
    "stuns": ["stun:stun.volcengine.com:3478"]
  }
}
```

响应示例（Cloudflare Calls）：
```json
{
  "code": 200,
  "message": "ok",
  "data": {
    "provider": "cloudflare",
    "app_id": "d82f...",
    "session_id": "cf-session-456",
    "track_name": "agent-audio",
    "stuns": ["stun:stun.cloudflare.com:3478"]
  }
}
```

#### 3.4.3 媒体与传输约定

- **音频格式**：Opus RTP，RTP clock rate 为 48000，SDP 明确声明单声道播放和 16000Hz 最大播放采样率；Voce 内部音频仍为 16000Hz、单声道、PCM16。
- **双向音轨**：服务端向远端发布机器人下行音频 Track，并订阅远端客户端上行音频 Track。
- **控制通道**：文本、字幕、控制和生命周期 Packet 通过名为 `voce` 的 DataChannel 传输。
- **重连与状态**：PeerConnection 短暂断开时 Workflow 进入 Paused；超过断线宽限期或进入 Failed/Closed 后释放旧绑定，客户端需重新 Attach。
- **部署模式**：WebRTC 端点只在 standalone 模式注册，Gateway 不代理该端点。

---

## 4. 边界处理与独占机制 (Boundaries & Errors)

### 4.1 独占连接 (Acquire & Release)

- **并发限制**: 一个 `session_id` 同时只能持有一个活跃的长连接。
- **策略**: **Exclusive Lock (优先占用保护)**。如果连接 A 存活，连接 B 带着同 ID 接入，B 将收到 `429/ResourceExhausted` 或 WS `1008` 错误。

### 4.2 强制销毁会话 (Terminate Session)

- **方法**: `DELETE`
- **路径**: `/sessions/{session_id}`
- **说明**: 停止该会话相关的 Workflow 并释放所有资源。
