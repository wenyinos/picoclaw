import { IconCode, IconDeviceFloppy, IconTag } from "@tabler/icons-react"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"

import { patchAppConfig, resetAppConfig } from "@/api/channels"
import {
  checkForUpdate,
  getSystemIsolation,
  reloadGateway,
  rollbackUpdate,
} from "@/api/gateway"
import { launcherFetch } from "@/api/http"
import { postLauncherDashboardSetup } from "@/api/launcher-auth"
import {
  getAutoStartStatus,
  getLauncherConfig,
  getSystemVersionInfo,
  setAutoStartEnabled as updateAutoStartEnabled,
  setLauncherConfig as updateLauncherConfig,
} from "@/api/system"
import { ConfigChangeNotice } from "@/components/config-change-notice"
import {
  AgentDefaultsSection,
  CronSection,
  DevicesSection,
  EvolutionSection,
  ExecSection,
  LauncherSection,
  MCPSection,
  RuntimeSection,
} from "@/components/config/config-sections"
import {
  type CoreConfigForm,
  EMPTY_FORM,
  EMPTY_LAUNCHER_FORM,
  type LauncherForm,
  type MCPServerForm,
  type TurnProfileForm,
  buildFormFromConfig,
  parseCIDRText,
  parseFloatField,
  parseIntField,
  parseJSONObjectField,
  parseMultilineList,
} from "@/components/config/form-model"
import { PageHeader } from "@/components/page-header"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { showSaveSuccessOrRestartToast } from "@/lib/restart-required"
import { refreshGatewayState } from "@/store/gateway"

function buildStringMapMergePatch(
  next: Record<string, string>,
  previous: Record<string, string>,
): Record<string, string | null> {
  const patch: Record<string, string | null> = { ...next }

  for (const key of Object.keys(previous)) {
    if (!(key in next)) {
      patch[key] = null
    }
  }

  return patch
}

function buildTurnProfilePatch(
  profile: TurnProfileForm,
): Record<string, unknown> {
  const result: Record<string, unknown> = {
    enabled: profile.enabled,
    history: { mode: profile.historyMode },
    system_prompt: { mode: profile.systemPromptMode },
    skills: { mode: profile.skillsMode },
    tools: { mode: profile.toolsMode },
  }

  if (profile.skillsMode === "custom") {
    result.skills = {
      mode: "custom",
      allow: parseMultilineList(profile.skillsAllowText),
    }
  }
  if (profile.toolsMode === "custom") {
    result.tools = {
      mode: "custom",
      allow: parseMultilineList(profile.toolsAllowText),
    }
  }

  return result
}

export function ConfigPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [form, setForm] = useState<CoreConfigForm>(EMPTY_FORM)
  const [baseline, setBaseline] = useState<CoreConfigForm>(EMPTY_FORM)
  const [launcherForm, setLauncherForm] =
    useState<LauncherForm>(EMPTY_LAUNCHER_FORM)
  const [launcherBaseline, setLauncherBaseline] =
    useState<LauncherForm>(EMPTY_LAUNCHER_FORM)
  const [autoStartEnabled, setAutoStartEnabled] = useState(false)
  const [autoStartBaseline, setAutoStartBaseline] = useState(false)
  const [saving, setSaving] = useState(false)
  const [showFactoryResetDialog, setShowFactoryResetDialog] = useState(false)

  const { data, isLoading, error } = useQuery({
    queryKey: ["config"],
    queryFn: async () => {
      const controller = new AbortController()
      const timer = setTimeout(() => controller.abort(), 5000)
      try {
        const res = await launcherFetch("/api/config", {
          signal: controller.signal,
        })
        if (!res.ok) {
          throw new Error(t("pages.config.load_error"))
        }
        return res.json()
      } finally {
        clearTimeout(timer)
      }
    },
  })

  const { data: launcherConfig, isLoading: isLauncherLoading } = useQuery({
    queryKey: ["system", "launcher-config"],
    queryFn: getLauncherConfig,
  })

  const { data: versionInfo } = useQuery({
    queryKey: ["system", "version"],
    queryFn: getSystemVersionInfo,
    staleTime: 5 * 60 * 1000,
  })

  const {
    data: autoStartStatus,
    isLoading: isAutoStartLoading,
    error: autoStartError,
  } = useQuery({
    queryKey: ["system", "autostart"],
    queryFn: getAutoStartStatus,
  })

  const { data: isolationInfo } = useQuery({
    queryKey: ["system", "isolation"],
    queryFn: getSystemIsolation,
    staleTime: 60 * 1000,
  })

  const {
    data: updateInfo,
    refetch: refetchUpdateCheck,
    isFetching: isCheckingUpdate,
  } = useQuery({
    queryKey: ["system", "update-check"],
    queryFn: () => checkForUpdate("stable"),
    enabled: false,
  })

  const [reloadingGateway, setReloadingGateway] = useState(false)
  const [rollingBackUpdate, setRollingBackUpdate] = useState(false)

  const handleReloadGateway = async () => {
    setReloadingGateway(true)
    try {
      await reloadGateway()
      toast.success(t("pages.config.ops.reload_success"))
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : t("pages.config.ops.reload_error"),
      )
    } finally {
      setReloadingGateway(false)
    }
  }

  const handleRollbackUpdate = async () => {
    setRollingBackUpdate(true)
    try {
      await rollbackUpdate()
      toast.success(t("pages.config.ops.rollback_success"))
      await refetchUpdateCheck()
    } catch (err) {
      toast.error(
        err instanceof Error
          ? err.message
          : t("pages.config.ops.rollback_error"),
      )
    } finally {
      setRollingBackUpdate(false)
    }
  }

  useEffect(() => {
    if (!data) return
    const parsed = buildFormFromConfig(data)
    setForm(parsed)
    setBaseline(parsed)
  }, [data])

  useEffect(() => {
    if (!launcherConfig) return
    const parsed: LauncherForm = {
      port: String(launcherConfig.port),
      publicAccess: launcherConfig.public,
      allowedCIDRsText: (launcherConfig.allowed_cidrs ?? []).join("\n"),
      allowLocalhostBypass: launcherConfig.allow_localhost_bypass ?? true,
      trustedProxyCIDRsText: (launcherConfig.trusted_proxy_cidrs ?? []).join(
        "\n",
      ),
      dashboardCurrentPassword: "",
      dashboardPassword: "",
      dashboardPasswordConfirm: "",
    }
    setLauncherForm(parsed)
    setLauncherBaseline(parsed)
  }, [launcherConfig])

  useEffect(() => {
    if (!autoStartStatus) return
    setAutoStartEnabled(autoStartStatus.enabled)
    setAutoStartBaseline(autoStartStatus.enabled)
  }, [autoStartStatus])

  const configDirty = JSON.stringify(form) !== JSON.stringify(baseline)
  const launcherSettingsDirty =
    launcherForm.port !== launcherBaseline.port ||
    launcherForm.publicAccess !== launcherBaseline.publicAccess ||
    launcherForm.allowedCIDRsText !== launcherBaseline.allowedCIDRsText ||
    launcherForm.allowLocalhostBypass !==
      launcherBaseline.allowLocalhostBypass ||
    launcherForm.trustedProxyCIDRsText !==
      launcherBaseline.trustedProxyCIDRsText
  const launcherPasswordDirty =
    launcherForm.dashboardCurrentPassword.trim() !== "" ||
    launcherForm.dashboardPassword.trim() !== "" ||
    launcherForm.dashboardPasswordConfirm.trim() !== ""
  const launcherDirty = launcherSettingsDirty || launcherPasswordDirty
  const autoStartDirty = autoStartEnabled !== autoStartBaseline
  const isDirty = configDirty || launcherDirty || autoStartDirty

  const autoStartSupported = autoStartStatus?.supported !== false
  const autoStartHint = autoStartError
    ? t("pages.config.autostart_load_error")
    : !autoStartSupported
      ? t("pages.config.autostart_unsupported")
      : t("pages.config.autostart_hint")

  const updateField = <K extends keyof CoreConfigForm>(
    key: K,
    value: CoreConfigForm[K],
  ) => {
    setForm((prev) => ({ ...prev, [key]: value }))
  }

  const updateLauncherField = <K extends keyof LauncherForm>(
    key: K,
    value: LauncherForm[K],
  ) => {
    setLauncherForm((prev) => ({ ...prev, [key]: value }))
  }

  const handleMCPServerAdd = () => {
    const nextIndex = form.mcpServers.length + 1
    const server: MCPServerForm = {
      id: `mcp-${Date.now()}-${nextIndex}`,
      name: "",
      enabled: true,
      deferredOverride: null,
      type: "stdio",
      url: "",
      command: "",
      argsText: "",
      envText: "{}",
      envFile: "",
      headersText: "{}",
    }
    updateField("mcpServers", [...form.mcpServers, server])
  }

  const handleMCPServerRemove = (id: string) => {
    updateField(
      "mcpServers",
      form.mcpServers.filter((server) => server.id !== id),
    )
  }

  const handleMCPServerFieldChange = <K extends keyof MCPServerForm>(
    id: string,
    key: K,
    value: MCPServerForm[K],
  ) => {
    updateField(
      "mcpServers",
      form.mcpServers.map((server) =>
        server.id === id ? { ...server, [key]: value } : server,
      ),
    )
  }

  const handleTurnProfileFieldChange = <K extends keyof TurnProfileForm>(
    key: K,
    value: TurnProfileForm[K],
  ) => {
    updateField("turnProfile", { ...form.turnProfile, [key]: value })
  }

  const handleReset = () => {
    setForm(baseline)
    setLauncherForm(launcherBaseline)
    setAutoStartEnabled(autoStartBaseline)
    toast.info(t("pages.config.reset_success"))
  }

  const handleFactoryReset = async () => {
    try {
      await resetAppConfig()
      const fresh = await launcherFetch("/api/config").then((r) => r.json())
      const parsed = buildFormFromConfig(fresh)
      setForm(parsed)
      setBaseline(parsed)
      await queryClient.invalidateQueries({ queryKey: ["config"] })
      await refreshGatewayState()
      toast.success(t("pages.config.factory_reset_success"))
    } catch (err) {
      toast.error(
        err instanceof Error
          ? err.message
          : t("pages.config.factory_reset_error"),
      )
    } finally {
      setShowFactoryResetDialog(false)
    }
  }

  const handleSave = async () => {
    try {
      setSaving(true)
      const currentPassword = launcherForm.dashboardCurrentPassword.trim()
      const password = launcherForm.dashboardPassword.trim()
      const confirm = launcherForm.dashboardPasswordConfirm.trim()
      if (launcherPasswordDirty) {
        if (!currentPassword) {
          throw new Error(t("pages.config.dashboard_current_password_required"))
        }
        if (!password) {
          throw new Error(t("pages.config.dashboard_password_required"))
        }
        if (password !== confirm) {
          throw new Error(t("pages.config.dashboard_password_mismatch"))
        }
        if (Array.from(password).length < 8) {
          throw new Error(t("pages.config.dashboard_password_min_length"))
        }
      }

      if (configDirty) {
        const workspace = form.workspace.trim()
        const dmScope = form.dmScope.trim()
        const dmScopeDirty =
          form.dmScopeMode !== baseline.dmScopeMode ||
          (form.dmScopeMode === "preset" && dmScope !== baseline.dmScope.trim())

        if (!workspace) {
          throw new Error(t("pages.config.validation.workspace_required"))
        }
        if (dmScopeDirty && form.dmScopeMode === "preset" && !dmScope) {
          throw new Error(t("pages.config.validation.session_scope_required"))
        }

        if (
          form.mcpEnabled &&
          form.mcpDiscoveryEnabled &&
          !form.mcpDiscoveryUseBM25 &&
          !form.mcpDiscoveryUseRegex
        ) {
          throw new Error(
            t("pages.config.validation.mcp_discovery_method_required"),
          )
        }

        const maxTokens = parseIntField(
          form.maxTokens,
          t("pages.config.validation.fields.max_tokens"),
          { min: 1 },
          t,
        )
        const temperature = form.temperature.trim()
          ? parseFloatField(
              form.temperature,
              t("pages.config.validation.fields.temperature"),
              { min: 0, max: 2 },
              t,
            )
          : baseline.temperature.trim() !== ""
            ? null
            : undefined
        const contextWindow = form.contextWindow.trim()
          ? parseIntField(
              form.contextWindow,
              t("pages.config.validation.fields.context_window"),
              { min: 1 },
              t,
            )
          : undefined
        const maxToolIterations = parseIntField(
          form.maxToolIterations,
          t("pages.config.validation.fields.max_tool_iterations"),
          { min: 1 },
          t,
        )
        const maxParallelTurns = parseIntField(
          form.maxParallelTurns,
          t("pages.config.validation.fields.max_parallel_turns"),
          { min: 1, max: 8 },
          t,
        )
        const toolFeedbackMaxArgsLength = parseIntField(
          form.toolFeedbackMaxArgsLength,
          t("pages.config.validation.fields.tool_feedback_max_args_length"),
          { min: 0 },
          t,
        )
        const summarizeMessageThreshold = parseIntField(
          form.summarizeMessageThreshold,
          t("pages.config.validation.fields.summarize_message_threshold"),
          { min: 1 },
          t,
        )
        const summarizeTokenPercent = parseIntField(
          form.summarizeTokenPercent,
          t("pages.config.validation.fields.summarize_token_percent"),
          { min: 1, max: 100 },
          t,
        )
        const turnProfile = buildTurnProfilePatch(form.turnProfile)
        const heartbeatInterval = parseIntField(
          form.heartbeatInterval,
          t("pages.config.validation.fields.heartbeat_interval"),
          { min: 1 },
          t,
        )
        const cronExecTimeoutMinutes = parseIntField(
          form.cronExecTimeoutMinutes,
          t("pages.config.validation.fields.cron_exec_timeout"),
          { min: 0 },
          t,
        )
        const evolutionMinTaskCount = parseIntField(
          form.evolutionMinTaskCount,
          t("pages.config.validation.fields.evolution_min_task_count"),
          { min: 1 },
          t,
        )
        const evolutionMinSuccessRatio = parseFloatField(
          form.evolutionMinSuccessRatio,
          t("pages.config.validation.fields.evolution_min_success_ratio"),
          { min: 0.01, max: 1 },
          t,
        )
        const mcpDiscoveryValidationEnabled =
          form.mcpEnabled && form.mcpDiscoveryEnabled
        const mcpDiscoveryPatch: Record<string, unknown> = {
          enabled: form.mcpDiscoveryEnabled,
          use_bm25: form.mcpDiscoveryUseBM25,
          use_regex: form.mcpDiscoveryUseRegex,
        }

        if (mcpDiscoveryValidationEnabled) {
          mcpDiscoveryPatch.ttl = parseIntField(
            form.mcpDiscoveryTTL,
            t("pages.config.validation.fields.mcp_discovery_ttl"),
            { min: 1 },
            t,
          )
          mcpDiscoveryPatch.max_search_results = parseIntField(
            form.mcpDiscoveryMaxSearchResults,
            t(
              "pages.config.validation.fields.mcp_discovery_max_search_results",
            ),
            { min: 1 },
            t,
          )
        }
        const execConfigPatch: Record<string, unknown> = {
          enabled: form.execEnabled,
        }

        let mcpServersPatch: Record<string, Record<string, unknown> | null> = {}
        if (form.mcpEnabled) {
          const baselineServerNames = new Set(
            baseline.mcpServers
              .map((server) => server.name.trim())
              .filter((name) => name !== ""),
          )

          const normalizedServers = form.mcpServers
            .map((server) => ({
              ...server,
              name: server.name.trim(),
              url: server.url.trim(),
              command: server.command.trim(),
              envFile: server.envFile.trim(),
            }))
            .filter((server) => server.name !== "")

          const serverNameCounts = new Map<string, number>()
          for (const server of normalizedServers) {
            serverNameCounts.set(
              server.name,
              (serverNameCounts.get(server.name) ?? 0) + 1,
            )
          }

          const duplicateNames = Array.from(serverNameCounts.entries())
            .filter(([, count]) => count > 1)
            .map(([name]) => name)
            .sort((a, b) => a.localeCompare(b))

          if (duplicateNames.length > 0) {
            throw new Error(
              t("pages.config.validation.mcp_duplicate_names", {
                names: duplicateNames.join(", "),
              }),
            )
          }

          const currentServerNames = new Set(
            normalizedServers.map((server) => server.name),
          )

          const removedServerEntries = Array.from(baselineServerNames)
            .filter((name) => !currentServerNames.has(name))
            .map((name) => [name, null] as const)

          const baselineServersByName = new Map(
            baseline.mcpServers
              .map((server) => ({
                ...server,
                name: server.name.trim(),
              }))
              .filter((server) => server.name !== "")
              .map((server) => [server.name, server] as const),
          )

          const upsertServerEntries = normalizedServers.map((server) => {
            const deferredPatch = { deferred: server.deferredOverride }
            const baselineServer = baselineServersByName.get(server.name)
            const shouldValidateServer = server.enabled

            if (server.type !== "stdio") {
              if (shouldValidateServer && server.url === "") {
                throw new Error(
                  t("pages.config.validation.mcp_url_required", {
                    name: server.name,
                  }),
                )
              }

              if (shouldValidateServer) {
                try {
                  const parsedURL = new URL(server.url)
                  if (
                    parsedURL.protocol !== "http:" &&
                    parsedURL.protocol !== "https:"
                  ) {
                    throw new Error("invalid protocol")
                  }
                } catch {
                  throw new Error(
                    t("pages.config.validation.mcp_url_invalid", {
                      name: server.name,
                    }),
                  )
                }
              }

              const baselineHeaders = baselineServer
                ? parseJSONObjectField(
                    baselineServer.headersText,
                    t("pages.config.validation.fields.mcp_saved_headers", {
                      name: server.name,
                    }),
                    t,
                  )
                : {}

              return [
                server.name,
                {
                  ...deferredPatch,
                  enabled: server.enabled,
                  type: server.type,
                  url: server.url,
                  headers: buildStringMapMergePatch(
                    parseJSONObjectField(
                      server.headersText,
                      t("pages.config.validation.fields.mcp_headers", {
                        name: server.name,
                      }),
                      t,
                    ),
                    baselineHeaders,
                  ),
                  command: null,
                  args: null,
                  env: null,
                  env_file: null,
                },
              ] as const
            }

            if (shouldValidateServer && server.command === "") {
              throw new Error(
                t("pages.config.validation.mcp_command_required", {
                  name: server.name,
                }),
              )
            }

            const baselineEnv = baselineServer
              ? parseJSONObjectField(
                  baselineServer.envText,
                  t("pages.config.validation.fields.mcp_saved_env", {
                    name: server.name,
                  }),
                  t,
                )
              : {}

            return [
              server.name,
              {
                ...deferredPatch,
                enabled: server.enabled,
                type: "stdio",
                command: server.command,
                args: parseMultilineList(server.argsText),
                env: buildStringMapMergePatch(
                  parseJSONObjectField(
                    server.envText,
                    t("pages.config.validation.fields.mcp_env", {
                      name: server.name,
                    }),
                    t,
                  ),
                  baselineEnv,
                ),
                env_file: server.envFile === "" ? null : server.envFile,
                url: null,
                headers: null,
              },
            ] as const
          })

          mcpServersPatch = Object.fromEntries([
            ...upsertServerEntries,
            ...removedServerEntries,
          ])
        }

        if (form.execEnabled) {
          execConfigPatch.allow_remote = form.allowRemote
          execConfigPatch.enable_deny_patterns = form.enableDenyPatterns
          execConfigPatch.custom_allow_patterns = parseMultilineList(
            form.customAllowPatternsText,
          )
          execConfigPatch.timeout_seconds = parseIntField(
            form.execTimeoutSeconds,
            t("pages.config.validation.fields.exec_timeout"),
            { min: 0 },
            t,
          )

          if (form.enableDenyPatterns) {
            execConfigPatch.custom_deny_patterns = parseMultilineList(
              form.customDenyPatternsText,
            )
          }
        }

        await patchAppConfig({
          agents: {
            defaults: {
              workspace,
              restrict_to_workspace: form.restrictToWorkspace,
              split_on_marker: form.splitOnMarker,
              tool_feedback: {
                enabled: form.toolFeedbackEnabled,
                max_args_length: toolFeedbackMaxArgsLength,
                separate_messages: form.toolFeedbackSeparateMessages,
              },
              max_tokens: maxTokens,
              temperature,
              context_window: contextWindow,
              max_tool_iterations: maxToolIterations,
              max_parallel_turns: maxParallelTurns,
              bot_language: form.botLanguage,
              summarize_message_threshold: summarizeMessageThreshold,
              summarize_token_percent: summarizeTokenPercent,
              turn_profile: turnProfile,
            },
          },
          ...(dmScopeDirty && form.dmScopeMode === "preset"
            ? { session: { dm_scope: dmScope } }
            : {}),
          evolution: {
            enabled: form.evolutionEnabled,
            mode: form.evolutionMode,
            state_dir:
              form.evolutionStateDir.trim() === ""
                ? null
                : form.evolutionStateDir.trim(),
            min_task_count: evolutionMinTaskCount,
            min_success_ratio: evolutionMinSuccessRatio,
            cold_path_trigger: form.evolutionColdPathTrigger,
            cold_path_times: parseMultilineList(
              form.evolutionColdPathTimesText,
            ),
          },
          tools: {
            cron: {
              allow_command: form.allowCommand,
              exec_timeout_minutes: cronExecTimeoutMinutes,
            },
            exec: execConfigPatch,
            mcp: {
              enabled: form.mcpEnabled,
              discovery: mcpDiscoveryPatch,
              servers: mcpServersPatch,
            },
          },
          heartbeat: {
            enabled: form.heartbeatEnabled,
            interval: heartbeatInterval,
          },
          devices: {
            enabled: form.devicesEnabled,
            monitor_usb: form.monitorUSB,
          },
        })

        setBaseline(form)
        queryClient.invalidateQueries({ queryKey: ["config"] })
      }

      let savedLauncherForm: LauncherForm | null = null
      if (launcherSettingsDirty) {
        const port = parseIntField(
          launcherForm.port,
          t("pages.config.validation.fields.service_port"),
          { min: 1, max: 65535 },
          t,
        )
        const allowedCIDRs = parseCIDRText(launcherForm.allowedCIDRsText)
        const trustedProxyCIDRs = parseCIDRText(
          launcherForm.trustedProxyCIDRsText,
        )
        const savedLauncherConfig = await updateLauncherConfig({
          port,
          public: launcherForm.publicAccess,
          allowed_cidrs: allowedCIDRs,
          allow_localhost_bypass: launcherForm.allowLocalhostBypass,
          trusted_proxy_cidrs: trustedProxyCIDRs,
        })
        const parsedLauncher: LauncherForm = {
          port: String(savedLauncherConfig.port),
          publicAccess: savedLauncherConfig.public,
          allowedCIDRsText: (savedLauncherConfig.allowed_cidrs ?? []).join(
            "\n",
          ),
          allowLocalhostBypass:
            savedLauncherConfig.allow_localhost_bypass ?? true,
          trustedProxyCIDRsText: (
            savedLauncherConfig.trusted_proxy_cidrs ?? []
          ).join("\n"),
          dashboardCurrentPassword: "",
          dashboardPassword: "",
          dashboardPasswordConfirm: "",
        }
        savedLauncherForm = parsedLauncher
        setLauncherForm(parsedLauncher)
        setLauncherBaseline(parsedLauncher)
        queryClient.setQueryData(
          ["system", "launcher-config"],
          savedLauncherConfig,
        )
      }

      let shouldRedirectToLogin = false
      if (launcherPasswordDirty) {
        const result = await postLauncherDashboardSetup(
          password,
          confirm,
          "",
          currentPassword,
        )
        if (!result.ok) {
          throw new Error(result.error)
        }

        const clearedLauncherForm = savedLauncherForm ?? {
          ...launcherForm,
          dashboardCurrentPassword: "",
          dashboardPassword: "",
          dashboardPasswordConfirm: "",
        }
        setLauncherForm(clearedLauncherForm)
        if (savedLauncherForm) {
          setLauncherBaseline(savedLauncherForm)
        }
        shouldRedirectToLogin = true
      }

      if (autoStartDirty) {
        if (!autoStartSupported) {
          throw new Error(t("pages.config.autostart_unsupported"))
        }
        const status = await updateAutoStartEnabled(autoStartEnabled)
        setAutoStartEnabled(status.enabled)
        setAutoStartBaseline(status.enabled)
        queryClient.setQueryData(["system", "autostart"], status)
      }

      if (shouldRedirectToLogin) {
        globalThis.location.assign("/launcher-login")
        return
      }

      const gateway = await refreshGatewayState({ force: true })
      showSaveSuccessOrRestartToast(
        t,
        t("pages.config.save_success"),
        t("navigation.config"),
        gateway?.restartRequired === true,
      )
    } catch (err) {
      toast.error(
        err instanceof Error ? err.message : t("pages.config.save_error"),
      )
    } finally {
      setSaving(false)
    }
  }

  const factoryResetButton = (
    <AlertDialog
      open={showFactoryResetDialog}
      onOpenChange={setShowFactoryResetDialog}
    >
      <AlertDialogTrigger asChild>
        <Button variant="destructive" disabled={saving}>
          {t("pages.config.factory_reset")}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {t("pages.config.factory_reset_confirm_title")}
          </AlertDialogTitle>
          <AlertDialogDescription>
            {t("pages.config.factory_reset_confirm_desc")}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t("common.cancel")}</AlertDialogCancel>
          <AlertDialogAction onClick={handleFactoryReset}>
            {t("pages.config.factory_reset_confirm")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )

  const actionButtons = (
    <div className="flex justify-end gap-2">
      {factoryResetButton}
      <Button
        variant="outline"
        onClick={handleReset}
        disabled={!isDirty || saving}
      >
        {t("common.reset")}
      </Button>
      <Button onClick={handleSave} disabled={!isDirty || saving}>
        <IconDeviceFloppy className="size-4" />
        {saving ? t("common.saving") : t("common.save")}
      </Button>
    </div>
  )

  return (
    <div className="flex h-full flex-col">
      <PageHeader
        title={t("navigation.config")}
        titleExtra={
          versionInfo && (
            <Badge
              variant="secondary"
              className="gap-1 font-mono text-[11px] font-normal opacity-80"
            >
              <IconTag className="size-3 opacity-70" />
              {versionInfo.version}
            </Badge>
          )
        }
        children={
          <Button variant="outline" asChild>
            <Link to="/config/raw">
              <IconCode className="size-4" />
              {t("pages.config.open_raw")}
            </Link>
          </Button>
        }
      />
      <div className="flex-1 overflow-auto p-3 lg:p-6">
        <div className="mx-auto w-full max-w-[1000px] space-y-6">
          {isLoading ? (
            <div className="text-muted-foreground py-6 text-sm">
              {t("labels.loading")}
            </div>
          ) : error ? (
            <div className="space-y-4">
              <div className="text-destructive py-6 text-sm">
                {t("pages.config.load_error")}
              </div>
              <div className="flex justify-end">{factoryResetButton}</div>
            </div>
          ) : (
            <div className="space-y-6">
              <LauncherSection
                launcherForm={launcherForm}
                onFieldChange={updateLauncherField}
                disabled={saving || isLauncherLoading}
              />

              <AgentDefaultsSection
                form={form}
                onFieldChange={updateField}
                onTurnProfileFieldChange={handleTurnProfileFieldChange}
              />

              <RuntimeSection form={form} onFieldChange={updateField} />

              <EvolutionSection form={form} onFieldChange={updateField} />

              <MCPSection
                form={form}
                onFieldChange={updateField}
                onAddServer={handleMCPServerAdd}
                onRemoveServer={handleMCPServerRemove}
                onServerFieldChange={handleMCPServerFieldChange}
              />

              <ExecSection form={form} onFieldChange={updateField} />

              <CronSection form={form} onFieldChange={updateField} />

              <DevicesSection
                form={form}
                onFieldChange={updateField}
                autoStartEnabled={autoStartEnabled}
                autoStartHint={autoStartHint}
                autoStartDisabled={
                  isAutoStartLoading ||
                  Boolean(autoStartError) ||
                  !autoStartSupported ||
                  saving
                }
                onAutoStartChange={setAutoStartEnabled}
              />

              <section className="space-y-4 rounded-lg border p-4">
                <div>
                  <h2 className="text-base font-semibold">
                    {t("pages.config.ops.title")}
                  </h2>
                  <p className="text-muted-foreground text-sm">
                    {t("pages.config.ops.description")}
                  </p>
                </div>
                <div className="grid gap-4 md:grid-cols-3">
                  <div className="space-y-2 rounded-md border p-3 text-sm">
                    <div className="font-medium">
                      {t("pages.config.ops.gateway_reload_title")}
                    </div>
                    <p className="text-muted-foreground text-xs">
                      {t("pages.config.ops.gateway_reload_desc")}
                    </p>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={reloadingGateway}
                      onClick={handleReloadGateway}
                    >
                      {reloadingGateway
                        ? t("pages.config.ops.reloading")
                        : t("pages.config.ops.reload_button")}
                    </Button>
                  </div>

                  <div className="space-y-2 rounded-md border p-3 text-sm">
                    <div className="font-medium">
                      {t("pages.config.ops.isolation_title")}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-xs">
                      <Badge variant="secondary">
                        {isolationInfo
                          ? t(
                              `pages.config.ops.isolation_status_${isolationInfo.status}`,
                            )
                          : t("labels.loading")}
                      </Badge>
                      {isolationInfo?.bwrap_path && (
                        <span className="text-muted-foreground font-mono">
                          {isolationInfo.bwrap_path}
                        </span>
                      )}
                    </div>
                    <p className="text-muted-foreground text-xs">
                      {t("pages.config.ops.isolation_desc")}
                    </p>
                  </div>

                  <div className="space-y-2 rounded-md border p-3 text-sm">
                    <div className="font-medium">
                      {t("pages.config.ops.update_title")}
                    </div>
                    <p className="text-muted-foreground text-xs">
                      {updateInfo
                        ? updateInfo.error
                          ? updateInfo.error
                          : updateInfo.update_available
                            ? t("pages.config.ops.update_available", {
                                latest: updateInfo.latest_version ?? "",
                              })
                            : t("pages.config.ops.update_up_to_date")
                        : t("pages.config.ops.update_desc")}
                    </p>
                    <div className="flex flex-wrap gap-2">
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={isCheckingUpdate}
                        onClick={() => void refetchUpdateCheck()}
                      >
                        {isCheckingUpdate
                          ? t("pages.config.ops.checking_update")
                          : t("pages.config.ops.check_update")}
                      </Button>
                      {updateInfo?.rollback_available && (
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={rollingBackUpdate}
                          onClick={handleRollbackUpdate}
                        >
                          {rollingBackUpdate
                            ? t("pages.config.ops.rolling_back")
                            : t("pages.config.ops.rollback_button")}
                        </Button>
                      )}
                    </div>
                  </div>
                </div>
              </section>

              {!isDirty && actionButtons}
            </div>
          )}
        </div>
      </div>
      {isDirty && (
        <div className="border-border/70 bg-background/95 supports-backdrop-filter:bg-background/80 shrink-0 border-t px-3 py-3 shadow-[0_-12px_30px_rgba(15,23,42,0.10)] backdrop-blur lg:px-6">
          <div className="mx-auto flex w-full max-w-[1000px] flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex-1">
              <ConfigChangeNotice
                kind="save"
                title={t("common.saveChangesTitle")}
                description={t("pages.config.unsaved_changes")}
              />
            </div>
            {actionButtons}
          </div>
        </div>
      )}
    </div>
  )
}
