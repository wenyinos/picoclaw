import { useTranslation } from "react-i18next"

import type { ChannelConfig } from "@/api/channels"
import {
  type ArrayFieldFlusher,
  ChannelArrayListField,
} from "@/components/channels/channel-array-list-field"
import {
  asStringArray,
  parseAllowFromInput,
} from "@/components/channels/channel-array-utils"
import { getSecretInputPlaceholder } from "@/components/channels/channel-config-fields"
import { Field, KeyInput, SwitchCardField } from "@/components/shared-form"
import { Card, CardContent } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"

interface QqFormProps {
  config: ChannelConfig
  onChange: (key: string, value: unknown) => void
  configuredSecrets: string[]
  fieldErrors?: Record<string, string>
  registerArrayFieldFlusher?: (
    fieldPath: string,
    flusher: ArrayFieldFlusher | null,
  ) => void
  arrayFieldResetVersion?: number
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : ""
}

function asBool(value: unknown): boolean {
  return value === true
}

function asRecord(value: unknown): Record<string, unknown> {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    return value as Record<string, unknown>
  }
  return {}
}

function asNumberInput(value: unknown): string {
  if (typeof value === "number") return String(value)
  if (typeof value === "string" && value !== "") return value
  return ""
}

export function QqForm({
  config,
  onChange,
  configuredSecrets,
  fieldErrors = {},
  registerArrayFieldFlusher,
  arrayFieldResetVersion,
}: QqFormProps) {
  const { t } = useTranslation()
  const groupTriggerConfig = asRecord(config.group_trigger)
  const transport =
    asString(config.transport).trim().toLowerCase() || "websocket"

  return (
    <div className="space-y-6">
      <Card className="shadow-sm">
        <CardContent className="divide-border/60 divide-y px-6 py-0 [&>div]:py-5">
          <Field
            label={t("channels.field.appId")}
            required
            hint={t("channels.form.desc.appId")}
            error={fieldErrors.app_id}
          >
            <Input
              value={asString(config.app_id)}
              onChange={(e) => onChange("app_id", e.target.value)}
              placeholder="YOUR_QQ_APP_ID"
            />
          </Field>

          <Field
            label={t("channels.field.appSecret")}
            required
            hint={t("channels.form.desc.appSecret")}
            error={fieldErrors.app_secret}
          >
            <KeyInput
              value={asString(config._app_secret)}
              onChange={(v) => onChange("_app_secret", v)}
              placeholder={getSecretInputPlaceholder(
                configuredSecrets,
                "app_secret",
                t("channels.field.secretHintSet"),
                t("channels.field.secretPlaceholder"),
              )}
            />
          </Field>
        </CardContent>
      </Card>

      <Card className="shadow-sm">
        <CardContent className="divide-border/60 divide-y px-6 py-0 [&>div]:py-5">
          <Field
            label={t("channels.field.transport")}
            hint={t("channels.form.desc.transport")}
          >
            <Select
              value={transport}
              onValueChange={(value) => onChange("transport", value)}
            >
              <SelectTrigger className="h-9">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="websocket">WebSocket</SelectItem>
                <SelectItem value="webhook">Webhook</SelectItem>
              </SelectContent>
            </Select>
          </Field>

          {transport === "webhook" && (
            <Field
              label={t("channels.field.webhookPath")}
              hint={t("channels.form.desc.webhookPath")}
            >
              <Input
                value={asString(config.webhook_path)}
                onChange={(e) => onChange("webhook_path", e.target.value)}
                placeholder="/webhook/qq"
              />
            </Field>
          )}

          <div>
            <SwitchCardField
              label={t("channels.field.sendMarkdown")}
              hint={t("channels.form.desc.sendMarkdown")}
              checked={asBool(config.send_markdown)}
              onCheckedChange={(checked) => onChange("send_markdown", checked)}
              ariaLabel={t("channels.field.sendMarkdown")}
            />
          </div>

          <Field
            label={t("channels.field.maxMessageLength")}
            hint={t("channels.form.desc.maxMessageLength")}
          >
            <Input
              type="number"
              min={0}
              value={asNumberInput(config.max_message_length)}
              onChange={(e) =>
                onChange(
                  "max_message_length",
                  e.target.value === "" ? 0 : Number(e.target.value),
                )
              }
              placeholder="2000"
            />
          </Field>

          <Field
            label={t("channels.field.maxBase64FileSizeMiB")}
            hint={t("channels.form.desc.maxBase64FileSizeMiB")}
          >
            <Input
              type="number"
              min={0}
              value={asNumberInput(config.max_base64_file_size_mib)}
              onChange={(e) =>
                onChange(
                  "max_base64_file_size_mib",
                  e.target.value === "" ? 0 : Number(e.target.value),
                )
              }
              placeholder="0"
            />
          </Field>
        </CardContent>
      </Card>

      <Card className="shadow-sm">
        <CardContent className="divide-border/60 divide-y px-6 py-0 [&>div]:py-5">
          <div>
            <SwitchCardField
              label={t("channels.field.voiceSilkEnabled")}
              hint={t("channels.form.desc.voiceSilkEnabled")}
              checked={asBool(config.voice_silk_enabled)}
              disabled={!asBool(config.voice_enabled)}
              onCheckedChange={(checked) =>
                onChange("voice_silk_enabled", checked)
              }
              ariaLabel={t("channels.field.voiceSilkEnabled")}
            />
          </div>
          <Field
            label={t("channels.field.voiceMaxSeconds")}
            hint={t("channels.form.desc.voiceMaxSeconds")}
          >
            <Select
              value={String(config.voice_max_seconds ?? 60)}
              onValueChange={(value) =>
                onChange("voice_max_seconds", Number(value))
              }
            >
              <SelectTrigger className="h-9">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {[5, 15, 30, 60].map((value) => (
                  <SelectItem key={value} value={String(value)}>
                    {value}s
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        </CardContent>
      </Card>

      <Card className="shadow-sm">
        <CardContent className="divide-border/60 divide-y px-6 py-0 [&>div]:py-5">
          <ChannelArrayListField
            label={t("channels.field.allowFrom")}
            hint={t("channels.form.desc.allowFrom")}
            value={asStringArray(config.allow_from)}
            onChange={(value) => onChange("allow_from", value)}
            placeholder={t("channels.field.allowFromPlaceholder")}
            parser={parseAllowFromInput}
            fieldPath="allow_from"
            registerFlusher={registerArrayFieldFlusher}
            resetVersion={arrayFieldResetVersion}
          />

          <ChannelArrayListField
            label={t("channels.field.allowedGroups")}
            hint={t("channels.form.desc.allowedGroups")}
            value={asStringArray(config.allowed_groups)}
            onChange={(value) => onChange("allowed_groups", value)}
            placeholder={t("channels.field.allowedGroupsPlaceholder")}
            parser={parseAllowFromInput}
            fieldPath="allowed_groups"
            registerFlusher={registerArrayFieldFlusher}
            resetVersion={arrayFieldResetVersion}
          />

          <div>
            <SwitchCardField
              label={t("channels.field.groupTriggerMentionOnly")}
              hint={t("channels.form.desc.groupTriggerMentionOnly")}
              checked={asBool(groupTriggerConfig.mention_only)}
              onCheckedChange={(checked) =>
                onChange("group_trigger", {
                  ...groupTriggerConfig,
                  mention_only: checked,
                })
              }
              ariaLabel={t("channels.field.groupTriggerMentionOnly")}
            />
          </div>

          <ChannelArrayListField
            label={t("channels.field.groupTriggerPrefixes")}
            hint={t("channels.form.desc.groupTriggerPrefixes")}
            value={asStringArray(groupTriggerConfig.prefixes)}
            onChange={(value) =>
              onChange("group_trigger", {
                ...groupTriggerConfig,
                prefixes: value,
              })
            }
            placeholder={t("channels.field.groupTriggerPrefixesPlaceholder")}
            parser={parseAllowFromInput}
            fieldPath="group_trigger.prefixes"
            registerFlusher={registerArrayFieldFlusher}
            resetVersion={arrayFieldResetVersion}
          />

          <div>
            <SwitchCardField
              label={t("channels.field.receiveAllGroupMessages")}
              hint={t("channels.form.desc.receiveAllGroupMessages")}
              checked={asBool(config.receive_all_group_messages)}
              onCheckedChange={(checked) =>
                onChange("receive_all_group_messages", checked)
              }
              ariaLabel={t("channels.field.receiveAllGroupMessages")}
            />
          </div>

          <div>
            <SwitchCardField
              label={t("channels.field.notifyGroupEvents")}
              hint={t("channels.form.desc.notifyGroupEvents")}
              checked={asBool(config.notify_group_events)}
              onCheckedChange={(checked) =>
                onChange("notify_group_events", checked)
              }
              ariaLabel={t("channels.field.notifyGroupEvents")}
            />
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
