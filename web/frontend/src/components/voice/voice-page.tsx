import {
  IconDeviceFloppy,
  IconPlayerPlay,
  IconRefresh,
  IconTrash,
} from "@tabler/icons-react"
import { useCallback, useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import {
  type VoiceCleanupConfig,
  type VoiceConfig,
  type VoiceProviderConfig,
  type VoiceProviderPreset,
  type VoiceProviderUpdate,
  type VoiceProviderVoiceOption,
  cleanVoiceCache,
  getVoiceConfig,
  testVoiceConfig,
  updateVoiceConfig,
} from "@/api/voice"
import { PageHeader } from "@/components/page-header"
import { Button } from "@/components/ui/button"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { ASRSettingsCard } from "@/components/voice/asr-settings-card"
import { VoiceCombobox } from "@/components/voice/voice-combobox"
import { useGateway } from "@/hooks/use-gateway"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

interface ProviderDraft {
  base_url: string
  model: string
  design_model: string
  default_mode: string
  default_voice: string
  voice_source: "preset" | "custom"
  default_style: string
  voice_design: string
  voice_design_mode: string
  default_instruction: string
  instruction_mode: string
  optimize_text_preview: boolean
  sample_rate: number
  api_key_set: boolean
  supported_modes: string[]
  voices: VoiceProviderVoiceOption[]
}

interface VoiceDraft {
  enabled: boolean
  active_provider: string
  providers: Record<string, ProviderDraft>
  media_cleanup: VoiceCleanupConfig
}

const MODE_LABEL_KEYS: Record<string, string> = {
  preset: "voice.modes.preset",
  style: "voice.modes.style",
  design: "voice.modes.design",
}

function buildDraft(data: VoiceConfig): VoiceDraft {
  const providers: Record<string, ProviderDraft> = {}
  for (const preset of data.presets) {
    const profile = data.providers[preset.id]
    providers[preset.id] = draftForProvider(preset, profile)
  }
  return {
    enabled: data.enabled,
    active_provider: data.active_provider || data.presets[0]?.id || "mimo",
    providers,
    media_cleanup: { ...data.media_cleanup },
  }
}

function draftForProvider(
  preset: VoiceProviderPreset,
  profile: VoiceProviderConfig | undefined,
): ProviderDraft {
  const voices = preset.voices || []
  const defaultVoice = profile?.default_voice || preset.default_voice
  return {
    base_url: profile?.base_url || preset.base_url,
    model: profile?.model || preset.model,
    design_model: profile?.design_model || preset.design_model || "",
    default_mode:
      profile?.default_mode || preset.supported_modes[0] || "preset",
    default_voice: defaultVoice,
    voice_source: voices.some((voice) => voice.id === defaultVoice)
      ? "preset"
      : "custom",
    default_style: profile?.default_style || "",
    voice_design: profile?.voice_design || "",
    voice_design_mode: profile?.voice_design_mode || "custom",
    default_instruction: profile?.default_instruction || "",
    instruction_mode: profile?.instruction_mode || "custom",
    optimize_text_preview: profile?.optimize_text_preview ?? false,
    sample_rate: profile?.sample_rate || preset.sample_rate || 0,
    api_key_set: profile?.api_key_set ?? false,
    supported_modes: profile?.supported_modes || preset.supported_modes,
    voices: preset.voices || [],
  }
}

function draftForSave(draft: VoiceDraft): VoiceDraft {
  return draft
}

function needsCustomDesignDescription(provider: ProviderDraft): boolean {
  return (
    provider.default_mode === "design" &&
    provider.voice_design_mode !== "auto" &&
    provider.voice_design.trim() === ""
  )
}

function supportsStyleInstruction(providerID: string): boolean {
  return providerID === "qwen-audio-tts" || providerID === "voice-studio"
}

function needsCustomStyleInstruction(
  providerID: string,
  provider: ProviderDraft,
): boolean {
  return (
    supportsStyleInstruction(providerID) &&
    provider.default_mode === "style" &&
    provider.instruction_mode !== "auto" &&
    provider.default_instruction.trim() === ""
  )
}

function buildProviderUpdate(
  provider: ProviderDraft,
  apiKey: string,
  clearAPIKey: boolean,
): VoiceProviderUpdate {
  const update: VoiceProviderUpdate = {
    base_url: provider.base_url.trim(),
    model: provider.model.trim(),
    design_model: provider.design_model.trim(),
    default_mode: provider.default_mode,
    default_voice: provider.default_voice.trim(),
    default_style: provider.default_style.trim(),
    voice_design: provider.voice_design.trim(),
    voice_design_mode: provider.voice_design_mode,
    default_instruction: provider.default_instruction.trim(),
    instruction_mode: provider.instruction_mode,
    optimize_text_preview: provider.optimize_text_preview,
    sample_rate: provider.sample_rate,
  }
  const key = apiKey.trim()
  if (key !== "") update.api_key = key
  if (clearAPIKey) update.clear_api_key = true
  return update
}

export function VoicePage() {
  const { t } = useTranslation()
  const {
    state: gatewayState,
    canStart,
    restartRequired,
    restart,
    loading: gatewayLoading,
  } = useGateway()
  const [draft, setDraft] = useState<VoiceDraft | null>(null)
  const [baseline, setBaseline] = useState("")
  const [apiKeys, setApiKeys] = useState<Record<string, string>>({})
  const [clearKeys, setClearKeys] = useState<Record<string, boolean>>({})
  const [ready, setReady] = useState(false)
  const [reason, setReason] = useState("")
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [cleaningCache, setCleaningCache] = useState(false)
  const [testResult, setTestResult] = useState<{
    kind: "success" | "error"
    message: string
  } | null>(null)
  const [error, setError] = useState("")

  const load = useCallback(async () => {
    setLoading(true)
    setError("")
    try {
      const data = await getVoiceConfig()
      const next = buildDraft(data)
      setDraft(next)
      setBaseline(JSON.stringify(next))
      setApiKeys({})
      setClearKeys({})
      setReady(data.ready)
      setReason(data.reason || "")
      setTestResult(null)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const isDirty = useMemo(() => {
    if (!draft) return false
    const hasKeyChange =
      Object.values(apiKeys).some((key) => key.trim() !== "") ||
      Object.values(clearKeys).some(Boolean)
    return hasKeyChange || JSON.stringify(draftForSave(draft)) !== baseline
  }, [apiKeys, baseline, clearKeys, draft])

  const activeProvider = draft?.providers[draft.active_provider]

  const updateProvider = <K extends keyof ProviderDraft>(
    id: string,
    key: K,
    value: ProviderDraft[K],
  ) => {
    setDraft((current) => {
      if (!current) return current
      const provider = current.providers[id]
      if (!provider) return current
      return {
        ...current,
        providers: {
          ...current.providers,
          [id]: { ...provider, [key]: value },
        },
      }
    })
  }

  const handleSave = async () => {
    if (!draft) return
    for (const [id, provider] of Object.entries(draft.providers)) {
      if (needsCustomDesignDescription(provider)) {
        setError(
          t(
            "voice.designDescriptionRequired",
            "Enter a custom voice design description, or switch to auto-generate.",
          ),
        )
        return
      }
      if (needsCustomStyleInstruction(id, provider)) {
        setError(
          t(
            "voice.instructionRequired",
            "Enter a custom style instruction, or switch to auto-generate.",
          ),
        )
        return
      }
    }
    setSaving(true)
    setError("")
    try {
      const providers: Record<string, VoiceProviderUpdate> = {}
      for (const [id, provider] of Object.entries(draft.providers)) {
        providers[id] = buildProviderUpdate(
          provider,
          apiKeys[id] || "",
          clearKeys[id] === true,
        )
      }
      await updateVoiceConfig({
        enabled: draft.enabled,
        active_provider: draft.active_provider,
        providers,
        media_cleanup: draft.media_cleanup,
      })
      const gateway = await refreshGatewayState({ force: true })
      showSaveSuccessOrRestartToast(
        t,
        t("voice.saveSuccess", "Voice settings saved"),
        t("voice.title", "Voice"),
        gateway?.restartRequired === true,
      )
      await load()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      toast.error(t("voice.saveError", "Failed to save voice settings"))
    } finally {
      setSaving(false)
    }
  }

  const handleTest = async () => {
    if (!draft) return
    const provider = draft.providers[draft.active_provider]
    if (!provider) {
      setTestResult({
        kind: "error",
        message: t("voice.testMissingProvider", "Select a provider first."),
      })
      return
    }
    if (needsCustomDesignDescription(provider)) {
      setTestResult({
        kind: "error",
        message: t(
          "voice.designDescriptionRequired",
          "Enter a custom voice design description, or switch to auto-generate.",
        ),
      })
      return
    }
    if (needsCustomStyleInstruction(draft.active_provider, provider)) {
      setTestResult({
        kind: "error",
        message: t(
          "voice.instructionRequired",
          "Enter a custom style instruction, or switch to auto-generate.",
        ),
      })
      return
    }

    setTesting(true)
    setTestResult(null)
    try {
      const result = await testVoiceConfig({
        provider: draft.active_provider,
        profile: buildProviderUpdate(
          provider,
          apiKeys[draft.active_provider] || "",
          clearKeys[draft.active_provider] === true,
        ),
      })
      const message = t("voice.testSuccess", {
        defaultValue:
          "Configuration test passed: {{bytes}} bytes in {{ms}} ms.",
        bytes: result.audio_bytes,
        ms: result.latency_ms,
      })
      setTestResult({ kind: "success", message })
      toast.success(message)
    } catch (err) {
      const message =
        err instanceof Error
          ? err.message
          : t("voice.testError", "Voice configuration test failed")
      setTestResult({ kind: "error", message })
      toast.error(message)
    } finally {
      setTesting(false)
    }
  }

  const handleCleanCache = async () => {
    setCleaningCache(true)
    try {
      const result = await cleanVoiceCache()
      toast.success(
        t("voice.cacheCleanSuccess", {
          defaultValue: "Cleaned {{count}} cached audio files.",
          count: result.removed_files,
        }),
      )
    } catch (err) {
      toast.error(
        err instanceof Error
          ? err.message
          : t("voice.cacheCleanError", "Failed to clean audio cache"),
      )
    } finally {
      setCleaningCache(false)
    }
  }

  const handleRestartGateway = () => {
    if (gatewayLoading || gatewayState !== "running" || !canStart) return
    void restart()
  }

  return (
    <div className="flex h-full flex-col">
      <PageHeader title={t("voice.title", "Voice")}>
        <Button
          variant="outline"
          onClick={() => void handleTest()}
          disabled={!draft || saving || testing}
        >
          <IconPlayerPlay className="size-4" />
          {testing
            ? t("voice.testing", "Testing...")
            : t("voice.test", "Test configuration")}
        </Button>
        <Button variant="outline" onClick={() => void load()} disabled={saving}>
          {t("common.reset", "Reset")}
        </Button>
        <Button onClick={() => void handleSave()} disabled={!isDirty || saving}>
          <IconDeviceFloppy className="size-4" />
          {saving ? t("common.saving", "Saving") : t("common.save", "Save")}
        </Button>
        {restartRequired && (
          <Button
            variant="secondary"
            className="bg-amber-500/15 text-amber-700 hover:bg-amber-500/25 hover:text-amber-800 dark:text-amber-300"
            onClick={handleRestartGateway}
            disabled={gatewayLoading || gatewayState !== "running" || !canStart}
          >
            <IconRefresh className="size-4" />
            {gatewayState === "restarting"
              ? t("voice.restarting", "Restarting...")
              : t("voice.restartGateway", "Restart Gateway")}
          </Button>
        )}
      </PageHeader>

      <div className="flex-1 overflow-auto p-3 lg:p-6">
        <div className="mx-auto w-full max-w-[1000px] space-y-6">
          {loading ? (
            <p className="text-muted-foreground py-6 text-sm">
              {t("labels.loading", "Loading...")}
            </p>
          ) : !draft ? (
            <p className="text-destructive py-6 text-sm">{error}</p>
          ) : (
            <>
              {error && (
                <div className="border-destructive/30 bg-destructive/10 text-destructive rounded-lg border px-4 py-3 text-sm">
                  {error}
                </div>
              )}
              {testResult && (
                <div
                  className={
                    testResult.kind === "success"
                      ? "rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-700 dark:text-emerald-300"
                      : "border-destructive/30 bg-destructive/10 text-destructive rounded-lg border px-4 py-3 text-sm"
                  }
                >
                  {testResult.message}
                </div>
              )}

              <Card>
                <CardHeader>
                  <CardTitle>
                    {t("voice.globalTitle", "Voice synthesis")}
                  </CardTitle>
                  <CardDescription>
                    {t(
                      "voice.globalDescription",
                      "Configure MiMo, Qwen-Audio-TTS or Voice Studio. Channel pages decide where voice is allowed.",
                    )}
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-5">
                  <div className="flex items-center justify-between gap-4">
                    <div>
                      <Label>
                        {t("voice.enabled", "Enable voice synthesis")}
                      </Label>
                      <p className="text-muted-foreground mt-1 text-sm">
                        {draft.enabled
                          ? ready
                            ? t("voice.ready", "Configuration is ready")
                            : reason ||
                              t("voice.notReady", "Configuration is incomplete")
                          : t("voice.disabled", "Disabled")}
                      </p>
                    </div>
                    <Switch
                      checked={draft.enabled}
                      onCheckedChange={(enabled) =>
                        setDraft({ ...draft, enabled })
                      }
                    />
                  </div>

                  <div className="grid gap-2">
                    <Label>{t("voice.provider", "Provider")}</Label>
                    <Select
                      value={draft.active_provider}
                      onValueChange={(value) =>
                        setDraft({ ...draft, active_provider: value })
                      }
                    >
                      <SelectTrigger className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="mimo">MiMo TTS</SelectItem>
                        <SelectItem value="qwen-audio-tts">
                          Qwen-Audio-TTS
                        </SelectItem>
                        <SelectItem value="voice-studio">
                          Voice Studio
                        </SelectItem>
                        <SelectItem value="openai">OpenAI TTS</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  {activeProvider && (
                    <div className="grid gap-4 md:grid-cols-2">
                      <div className="grid gap-2 md:col-span-2">
                        <Label>{t("voice.baseURL", "Base URL")}</Label>
                        <Input
                          value={activeProvider.base_url}
                          onChange={(event) =>
                            updateProvider(
                              draft.active_provider,
                              "base_url",
                              event.target.value,
                            )
                          }
                          placeholder="https://..."
                        />
                      </div>
                      <div className="grid gap-2">
                        <Label>{t("voice.model", "Model")}</Label>
                        <Input
                          value={activeProvider.model}
                          onChange={(event) =>
                            updateProvider(
                              draft.active_provider,
                              "model",
                              event.target.value,
                            )
                          }
                        />
                      </div>
                      {activeProvider.voices.length > 0 && (
                        <div className="grid gap-2">
                          <Label>
                            {t("voice.voiceSource", "Voice source")}
                          </Label>
                          <Select
                            value={activeProvider.voice_source}
                            onValueChange={(value) => {
                              const source =
                                value === "custom" ? "custom" : "preset"
                              if (source === "preset") {
                                const known = activeProvider.voices.some(
                                  (voice) =>
                                    voice.id === activeProvider.default_voice,
                                )
                                if (
                                  !known &&
                                  activeProvider.voices.length > 0
                                ) {
                                  updateProvider(
                                    draft.active_provider,
                                    "default_voice",
                                    activeProvider.voices[0].id,
                                  )
                                }
                              }
                              updateProvider(
                                draft.active_provider,
                                "voice_source",
                                source,
                              )
                            }}
                          >
                            <SelectTrigger className="w-full">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="preset">
                                {t(
                                  "voice.voiceSourcePreset",
                                  "Platform voice list",
                                )}
                              </SelectItem>
                              <SelectItem value="custom">
                                {t(
                                  "voice.voiceSourceCustom",
                                  "Custom voice ID",
                                )}
                              </SelectItem>
                            </SelectContent>
                          </Select>
                        </div>
                      )}
                      <div className="grid gap-2 md:col-span-2">
                        <Label>{t("voice.voice", "Default voice")}</Label>
                        {activeProvider.voice_source === "custom" ? (
                          <Input
                            value={activeProvider.default_voice}
                            placeholder={t(
                              "voice.customVoicePlaceholder",
                              "Enter the platform voice ID (UUID)",
                            )}
                            onChange={(event) =>
                              updateProvider(
                                draft.active_provider,
                                "default_voice",
                                event.target.value,
                              )
                            }
                          />
                        ) : activeProvider.voices.length > 0 ? (
                          <VoiceCombobox
                            value={activeProvider.default_voice}
                            options={activeProvider.voices}
                            onChange={(value) =>
                              updateProvider(
                                draft.active_provider,
                                "default_voice",
                                value,
                              )
                            }
                          />
                        ) : (
                          <Input
                            value={activeProvider.default_voice}
                            onChange={(event) =>
                              updateProvider(
                                draft.active_provider,
                                "default_voice",
                                event.target.value,
                              )
                            }
                          />
                        )}
                      </div>
                      {draft.active_provider === "voice-studio" && (
                        <p className="text-muted-foreground text-xs md:col-span-2">
                          {t(
                            "voice.voiceStudioHint",
                            "Voice cloning is not performed by PicoClaw. Clone the voice in the Voice Studio console, then paste its voice ID (UUID) into Default voice; the picker lists platform system voices. The Base URL must stay the platform origin without a path.",
                          )}
                        </p>
                      )}
                      {draft.active_provider === "mimo" && (
                        <>
                          <div className="grid gap-2">
                            <Label>
                              {t("voice.designModel", "Design model")}
                            </Label>
                            <Input
                              value={activeProvider.design_model}
                              onChange={(event) =>
                                updateProvider(
                                  "mimo",
                                  "design_model",
                                  event.target.value,
                                )
                              }
                            />
                          </div>
                        </>
                      )}
                      <div className="grid gap-2">
                        <Label>{t("voice.defaultMode", "Default mode")}</Label>
                        <Select
                          value={activeProvider.default_mode}
                          onValueChange={(value) =>
                            updateProvider(
                              draft.active_provider,
                              "default_mode",
                              value,
                            )
                          }
                        >
                          <SelectTrigger className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {activeProvider.supported_modes.map((mode) => (
                              <SelectItem key={mode} value={mode}>
                                {t(
                                  MODE_LABEL_KEYS[mode] || "voice.modes.preset",
                                  {
                                    defaultValue: mode,
                                  },
                                )}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      {draft.active_provider === "mimo" &&
                        activeProvider.default_mode === "style" && (
                          <div className="grid gap-2 md:col-span-2">
                            <Label>
                              {t("voice.defaultStyle", "Default style")}
                            </Label>
                            <Textarea
                              value={activeProvider.default_style}
                              onChange={(event) =>
                                updateProvider(
                                  "mimo",
                                  "default_style",
                                  event.target.value,
                                )
                              }
                            />
                          </div>
                        )}
                      {draft.active_provider === "mimo" &&
                        activeProvider.default_mode === "design" && (
                          <>
                            <div className="grid gap-2 md:col-span-2">
                              <Label>
                                {t("voice.designSource", "Description source")}
                              </Label>
                              <Select
                                value={activeProvider.voice_design_mode}
                                onValueChange={(value) =>
                                  updateProvider(
                                    "mimo",
                                    "voice_design_mode",
                                    value,
                                  )
                                }
                              >
                                <SelectTrigger className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="custom">
                                    {t(
                                      "voice.designSourceCustom",
                                      "Custom preset",
                                    )}
                                  </SelectItem>
                                  <SelectItem value="auto">
                                    {t(
                                      "voice.designSourceAuto",
                                      "Auto-generate",
                                    )}
                                  </SelectItem>
                                </SelectContent>
                              </Select>
                              <p className="text-muted-foreground text-xs">
                                {activeProvider.voice_design_mode === "auto"
                                  ? t(
                                      "voice.designSourceAutoHint",
                                      "send_tts asks the text model to generate one sentence from the voice request.",
                                    )
                                  : t(
                                      "voice.designSourceCustomHint",
                                      "The preset below is used for every design-mode request.",
                                    )}
                              </p>
                            </div>
                            {activeProvider.voice_design_mode !== "auto" && (
                              <div className="grid gap-2 md:col-span-2">
                                <Label>
                                  {t(
                                    "voice.designDescription",
                                    "Voice design description",
                                  )}
                                </Label>
                                <Textarea
                                  value={activeProvider.voice_design}
                                  onChange={(event) =>
                                    updateProvider(
                                      "mimo",
                                      "voice_design",
                                      event.target.value,
                                    )
                                  }
                                />
                              </div>
                            )}
                            <div className="flex items-center justify-between gap-4 md:col-span-2">
                              <Label>
                                {t(
                                  "voice.optimizePreview",
                                  "Optimize text preview",
                                )}
                              </Label>
                              <Switch
                                checked={activeProvider.optimize_text_preview}
                                onCheckedChange={(checked) =>
                                  updateProvider(
                                    "mimo",
                                    "optimize_text_preview",
                                    checked,
                                  )
                                }
                              />
                            </div>
                          </>
                        )}
                      {supportsStyleInstruction(draft.active_provider) &&
                        activeProvider.default_mode === "style" && (
                          <>
                            <div className="grid gap-2 md:col-span-2">
                              <Label>
                                {t(
                                  "voice.instructionSource",
                                  "Instruction source",
                                )}
                              </Label>
                              <Select
                                value={activeProvider.instruction_mode}
                                onValueChange={(value) =>
                                  updateProvider(
                                    draft.active_provider,
                                    "instruction_mode",
                                    value,
                                  )
                                }
                              >
                                <SelectTrigger className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="custom">
                                    {t(
                                      "voice.instructionSourceCustom",
                                      "Custom preset",
                                    )}
                                  </SelectItem>
                                  <SelectItem value="auto">
                                    {t(
                                      "voice.instructionSourceAuto",
                                      "Auto-generate",
                                    )}
                                  </SelectItem>
                                </SelectContent>
                              </Select>
                              <p className="text-muted-foreground text-xs">
                                {activeProvider.instruction_mode === "auto"
                                  ? t(
                                      "voice.instructionSourceAutoHint",
                                      "send_tts asks the text model to generate one sentence from the voice request.",
                                    )
                                  : t(
                                      "voice.instructionSourceCustomHint",
                                      "The preset below is used for every style-mode request.",
                                    )}
                              </p>
                            </div>
                            {activeProvider.instruction_mode !== "auto" && (
                              <div className="grid gap-2 md:col-span-2">
                                <Label>
                                  {t(
                                    "voice.defaultInstruction",
                                    "Default instruction",
                                  )}
                                </Label>
                                <Textarea
                                  value={activeProvider.default_instruction}
                                  onChange={(event) =>
                                    updateProvider(
                                      draft.active_provider,
                                      "default_instruction",
                                      event.target.value,
                                    )
                                  }
                                />
                              </div>
                            )}
                          </>
                        )}
                      <div className="grid gap-2 md:col-span-2">
                        <Label>{t("voice.apiKey", "API Key")}</Label>
                        <Input
                          type="password"
                          autoComplete="new-password"
                          value={apiKeys[draft.active_provider] || ""}
                          placeholder={
                            activeProvider.api_key_set &&
                            !clearKeys[draft.active_provider]
                              ? t(
                                  "voice.apiKeyConfigured",
                                  "Configured; leave blank to keep it",
                                )
                              : t("voice.apiKeyPlaceholder", "Enter API Key")
                          }
                          onChange={(event) =>
                            setApiKeys({
                              ...apiKeys,
                              [draft.active_provider]: event.target.value,
                            })
                          }
                        />
                        {activeProvider.api_key_set && (
                          <button
                            type="button"
                            className="text-muted-foreground hover:text-destructive flex w-fit items-center gap-1 text-xs"
                            onClick={() =>
                              setClearKeys({
                                ...clearKeys,
                                [draft.active_provider]:
                                  !clearKeys[draft.active_provider],
                              })
                            }
                          >
                            <IconTrash className="size-3" />
                            {clearKeys[draft.active_provider]
                              ? t("voice.keepAPIKey", "Keep stored key")
                              : t("voice.clearAPIKey", "Clear stored key")}
                          </button>
                        )}
                      </div>
                    </div>
                  )}
                </CardContent>
              </Card>

              <ASRSettingsCard />

              <Card>
                <CardHeader>
                  <CardTitle>{t("voice.cacheTitle", "Audio cache")}</CardTitle>
                  <CardDescription>
                    {t(
                      "voice.cacheDescription",
                      "Uses the shared media cleanup policy for generated audio.",
                    )}
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-4">
                  <div className="flex items-center justify-between">
                    <Label>
                      {t("voice.cacheEnabled", "Automatic cleanup")}
                    </Label>
                    <Switch
                      checked={draft.media_cleanup.enabled}
                      onCheckedChange={(enabled) =>
                        setDraft({
                          ...draft,
                          media_cleanup: {
                            ...draft.media_cleanup,
                            enabled,
                          },
                        })
                      }
                    />
                  </div>
                  <div className="grid gap-4 md:grid-cols-2">
                    <div className="grid gap-2">
                      <Label>{t("voice.maxAge", "Keep audio (minutes)")}</Label>
                      <Input
                        type="number"
                        min={1}
                        value={draft.media_cleanup.max_age_minutes}
                        onChange={(event) =>
                          setDraft({
                            ...draft,
                            media_cleanup: {
                              ...draft.media_cleanup,
                              max_age_minutes: Number(event.target.value),
                            },
                          })
                        }
                      />
                    </div>
                    <div className="grid gap-2">
                      <Label>
                        {t("voice.interval", "Cleanup interval (minutes)")}
                      </Label>
                      <Input
                        type="number"
                        min={1}
                        value={draft.media_cleanup.interval_minutes}
                        onChange={(event) =>
                          setDraft({
                            ...draft,
                            media_cleanup: {
                              ...draft.media_cleanup,
                              interval_minutes: Number(event.target.value),
                            },
                          })
                        }
                      />
                    </div>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      type="button"
                      variant="outline"
                      onClick={() => void handleCleanCache()}
                      disabled={cleaningCache}
                    >
                      <IconTrash className="size-4" />
                      {cleaningCache
                        ? t("voice.cleaningCache", "Cleaning...")
                        : t("voice.cleanCache", "Clean audio cache")}
                    </Button>
                    <p className="text-muted-foreground text-xs">
                      {t(
                        "voice.cleanCacheHint",
                        "Removes cached TTS MP3 files older than one minute.",
                      )}
                    </p>
                  </div>
                </CardContent>
              </Card>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
