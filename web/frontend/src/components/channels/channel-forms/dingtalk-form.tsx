import { useTranslation } from "react-i18next"

import type { ChannelConfig } from "@/api/channels"
import { Field, SwitchCardField } from "@/components/shared-form"
import { Card, CardContent } from "@/components/ui/card"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"

interface DingTalkFormProps {
  config: ChannelConfig
  onChange: (key: string, value: unknown) => void
}

function asString(value: unknown): string {
  return typeof value === "string" ? value : ""
}

function asBool(value: unknown): boolean {
  return value === true
}

export function DingTalkForm({ config, onChange }: DingTalkFormProps) {
  const { t } = useTranslation()
  const replyFormat = asString(config.reply_format) || "card"

  return (
    <Card className="shadow-sm">
      <CardContent className="divide-border/60 divide-y px-6 py-0 [&>div]:py-5">
        <Field
          label={t("channels.field.replyFormat")}
          hint={t("channels.form.desc.replyFormat")}
        >
          <Select
            value={replyFormat}
            onValueChange={(value) => onChange("reply_format", value)}
          >
            <SelectTrigger className="h-9">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="card">
                {t("channels.field.replyFormatCard")}
              </SelectItem>
              <SelectItem value="text">
                {t("channels.field.replyFormatText")}
              </SelectItem>
            </SelectContent>
          </Select>
        </Field>

        <div>
          <SwitchCardField
            label={t("channels.field.cardMenu")}
            hint={t("channels.form.desc.cardMenu")}
            checked={asBool(config.card_menu)}
            onCheckedChange={(checked) => onChange("card_menu", checked)}
            ariaLabel={t("channels.field.cardMenu")}
          />
        </div>
      </CardContent>
    </Card>
  )
}
