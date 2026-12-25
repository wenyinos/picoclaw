---
id: whatsapp-native
title: WhatsApp 原生
---

# WhatsApp 原生

`whatsapp_native` 通过 [whatsmeow](https://github.com/tulir/whatsmeow) 直接连接 WhatsApp Web 协议。它是独立通道类型，**默认不编译进二进制**。

## 构建要求

```bash
go build -tags whatsapp_native ./cmd/picoclaw
```

未带该标签的二进制会报：

```text
whatsapp native not compiled in; build with -tags whatsapp_native
```

## 配置

```json
{
  "channel_list": {
    "whatsapp_native": {
      "enabled": true,
      "type": "whatsapp_native",
      "allow_from": [],
      "settings": {
        "session_store_path": "~/.picoclaw/workspace/whatsapp"
      }
    }
  }
}
```

首次运行会在终端打印二维码，用 WhatsApp → 设置 → 已关联设备扫码。会话保存在 `session_store_path`；省略时使用 `<workspace>/whatsapp`。

## 配置项

| 字段 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `enabled` | bool | `false` | 是否启用 |
| `session_store_path` | string | `<workspace>/whatsapp` | whatsmeow 会话目录 |
| `allow_from` | array | `[]` | 允许交互的手机号 |
| `reasoning_channel_id` | string | `""` | 把思考过程输出到单独会话 |

## 重新配对

停止 PicoClaw，删除会话目录后重新启动：

```bash
rm -rf ~/.picoclaw/workspace/whatsapp
```

## 说明

- 原生模式内存占用更高，适合无法运行 bridge 的场景。
- 普通 `whatsapp` 类型始终走 bridge；在它上面设置 `use_native` 不会切换到原生模式。

## 1.1.0 LID 自聊

原生渠道在手机号 JID 之外识别 `@lid` 自聊。该聊天禁用消息编辑，改为发送新的完整回答，避免占位消息停留在旧内容。

## 引用消息

用户回复一条消息时，PicoClaw 会把一层引用消息作为当前 turn 的不可信参考数据传给模型：引用文字和作者会进入引用块，引用图片会下载并沿用现有图片限制，引用文件/语音/视频只保留类型和文件名。引用文字不会参与命令、审批或问题回答判定。
