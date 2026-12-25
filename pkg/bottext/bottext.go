// Package bottext provides the fixed, user-visible text used by IM commands
// and channel menus. It is intentionally separate from the dashboard i18n:
// dashboard translations live in web/frontend, while bot text is rendered by
// the Go runtime and must be available without a browser.
package bottext

import (
	"fmt"
	"strings"
)

const DefaultLanguage = "zh"

// SupportedLanguages lists the bot text locales. The order is also the order
// used by the dashboard selector.
var SupportedLanguages = []string{"zh", "en", "pt-BR", "bn-IN", "cs"}

// Normalize maps CLI/config spellings to the canonical locale code.
func Normalize(language string) string {
	value := strings.ToLower(strings.TrimSpace(language))
	switch value {
	case "", "zh", "zh-cn", "zh-hans", "chinese", "中文":
		return "zh"
	case "en", "en-us", "en-gb", "english":
		return "en"
	case "pt", "pt-br", "pt_br", "portuguese":
		return "pt-BR"
	case "bn", "bn-in", "bn_in", "bengali":
		return "bn-IN"
	case "cs", "cs-cz", "czech":
		return "cs"
	default:
		return DefaultLanguage
	}
}

// IsSupported reports whether language resolves to a supported locale.
func IsSupported(language string) bool {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "",
		"zh", "zh-cn", "zh-hans", "chinese", "中文",
		"en", "en-us", "en-gb", "english",
		"pt", "pt-br", "pt_br", "portuguese",
		"bn", "bn-in", "bn_in", "bengali",
		"cs", "cs-cz", "czech":
		return true
	default:
		return false
	}
}

// T returns a translated fixed text. Unknown keys fall back to English, then
// Chinese, then the key itself. Extra arguments are passed to fmt.Sprintf.
func T(language, key string, args ...any) string {
	normalized := Normalize(language)
	text := lookup(normalized, key)
	if text == "" && normalized != "en" {
		text = lookup("en", key)
	}
	if text == "" && normalized != DefaultLanguage {
		text = lookup(DefaultLanguage, key)
	}
	if text == "" {
		text = key
	}
	if len(args) > 0 {
		return fmt.Sprintf(text, args...)
	}
	return text
}

// CommandDescription returns the localized description for a slash command.
// The fallback is the English description carried by commands.Definition.
func CommandDescription(language, command, fallback string) string {
	if text := lookup(Normalize(language), "cmd."+command+".desc"); text != "" {
		return text
	}
	if fallback != "" {
		return fallback
	}
	return command
}

// LanguageLabel returns the native label shown in the language selector.
func LanguageLabel(language string) string {
	switch Normalize(language) {
	case "en":
		return "English"
	case "pt-BR":
		return "Português (Brasil)"
	case "bn-IN":
		return "বাংলা (ভারত)"
	case "cs":
		return "Čeština"
	default:
		return "简体中文"
	}
}

func lookup(language, key string) string {
	if catalog, ok := catalogs[language]; ok {
		return catalog[key]
	}
	return ""
}

var catalogs = map[string]map[string]string{
	"zh": {
		"menu.footer":         "使用 /menu 或 /m 再次显示此列表。",
		"feishu.menu.title":   "快捷菜单",
		"feishu.menu.hint":    "选择下方命令，或直接在聊天中输入。",
		"menu.title":          "PicoClaw 命令",
		"menu.header":         "命令：",
		"help.header":         "可用命令：",
		"usage.prefix":        "用法：",
		"unknown.option":      "未知选项：%s。用法：%s",
		"unavailable":         "当前上下文不可用该命令。",
		"command.direct_only": "该命令仅限私聊使用。",
		"no.commands":         "没有可用命令。",
		"session.header":      "会话：",
		"session.empty":       "没有找到会话。",
		"session.bound":       "当前聊天已绑定到会话 %s。",
		"session.hint":        "使用 /session <id> 绑定当前聊天。",
		"session.more":        "... 还有 %d 个",
		"session.messages":    "（%d 条消息）",
		"session.bind_failed": "绑定会话失败：%s",
		"guard.tool_markup":   "回复中含有工具调用原文，已隐藏。请在会话记录中查看本轮详情。",
		"queue.receipt":       "已排队，当前任务结束后处理。",
		"voice.fallback_file": "语音超过 60 秒或编码失败，已作为文件发送。",
		"pairing.dm_prompt":   "当前私聊尚未完成配对授权，消息暂未处理。\n\n配对码：%s\n\n请将该配对码提供给管理员，在 Web 控制台「渠道 → %s → 配对管理」中点击批准（15 分钟内有效）。批准后直接重新发送消息即可开始对话。",
		"cmd.start.desc":      "启动机器人",
		"cmd.help.desc":       "显示帮助信息",
		"cmd.stop.desc":       "停止当前任务",
		"cmd.show.desc":       "显示当前配置",
		"cmd.list.desc":       "列出可用选项",
		"cmd.use.desc":        "强制本次请求使用指定技能",
		"cmd.btw.desc":        "侧问一个问题，不改变会话历史",
		"cmd.switch.desc":     "切换模型",
		"cmd.check.desc":      "检查渠道可用性",
		"cmd.clear.desc":      "清空聊天历史",
		"cmd.context.desc":    "显示当前会话上下文用量",
		"cmd.subagents.desc":  "显示运行中的子代理与任务树",
		"cmd.reload.desc":     "重新加载配置文件",
		"cmd.new.desc":        "开始新会话",
		"cmd.status.desc":     "显示机器人、模型、会话与任务状态",
		"cmd.version.desc":    "显示当前 PicoClaw 版本",
		"cmd.model.desc":      "列出或切换当前会话模型",
		"cmd.reasoning.desc":  "显示模型推理设置",
		"cmd.compact.desc":    "压缩当前会话上下文",
		"cmd.session.desc":    "列出会话或将当前聊天绑定到某个会话",
		"cmd.workspace.desc":  "列出或切换 Agent 工作区",
		"cmd.history.desc":    "显示当前会话最近消息",
		"cmd.steer.desc":      "向运行中的任务追加指令",
		"cmd.batch.desc":      "开始收集最多 10 条文本消息（私聊）",
		"cmd.send.desc":       "提交已收集的批量消息",
		"cmd.cancel.desc":     "取消批量输入并丢弃已收集消息",
		"cmd.menu.desc":       "显示命令菜单",
		"cmd.permission.desc": "显示当前聊天的权限模型",
		"cmd.delivery.desc":   "将当前会话绑定到主动投递目标",
	},
	"en": {
		"menu.footer":         "Use /menu or /m to show this list again.",
		"feishu.menu.title":   "Quick Menu",
		"feishu.menu.hint":    "Choose a command below, or type it directly in the chat.",
		"menu.title":          "PicoClaw commands",
		"menu.header":         "Commands:",
		"help.header":         "Available commands:",
		"usage.prefix":        "Usage: ",
		"unknown.option":      "Unknown option: %s. Usage: %s",
		"unavailable":         "Command unavailable in current context.",
		"command.direct_only": "This command is only available in private chats.",
		"no.commands":         "No commands available.",
		"session.header":      "Sessions:",
		"session.empty":       "No sessions found.",
		"session.bound":       "This chat is now bound to session %s.",
		"session.hint":        "Use /session <id> to bind this chat.",
		"session.more":        "... and %d more",
		"session.messages":    " (%d messages)",
		"session.bind_failed": "Failed to bind session: %s",
		"guard.tool_markup":   "Tool call output hidden. See the session log for details.",
		"queue.receipt":       "Queued. I'll handle this after the current task finishes.",
		"voice.fallback_file": "Voice exceeded 60 seconds or encoding failed; sent as a file.",
		"pairing.dm_prompt":   "This direct chat is not authorized yet, so your message was not processed.\n\nPairing code: %s\n\nPlease share this code with the administrator to approve it in the Web Dashboard (Channels -> %s -> Pairing) within 15 minutes. After approval, send your message again to start chatting.",
		"cmd.start.desc":      "Start the bot",
		"cmd.help.desc":       "Show this help message",
		"cmd.stop.desc":       "Stop the current task",
		"cmd.show.desc":       "Show current configuration",
		"cmd.list.desc":       "List available options",
		"cmd.use.desc":        "Force a specific installed skill for one request",
		"cmd.btw.desc":        "Ask a side question without changing session history",
		"cmd.switch.desc":     "Switch model",
		"cmd.check.desc":      "Check channel availability",
		"cmd.clear.desc":      "Clear the chat history",
		"cmd.context.desc":    "Show current session context usage",
		"cmd.subagents.desc":  "Show running subagents and task tree",
		"cmd.reload.desc":     "Reload the configuration file",
		"cmd.new.desc":        "Start a new session",
		"cmd.status.desc":     "Show bot, model, session and task status",
		"cmd.version.desc":    "Show the running PicoClaw version",
		"cmd.model.desc":      "List or switch the model for the current session",
		"cmd.reasoning.desc":  "Show model reasoning settings",
		"cmd.compact.desc":    "Compress the current session context",
		"cmd.session.desc":    "List sessions or bind this chat to one",
		"cmd.workspace.desc":  "List or switch the agent workspace",
		"cmd.history.desc":    "Show recent messages in the current session",
		"cmd.steer.desc":      "Add an instruction to the running task",
		"cmd.batch.desc":      "Start collecting up to 10 text messages (private chats)",
		"cmd.send.desc":       "Submit the collected batch messages",
		"cmd.cancel.desc":     "Cancel batch input and discard collected messages",
		"cmd.menu.desc":       "Show the command menu",
		"cmd.permission.desc": "Show the permission model for this chat",
		"cmd.delivery.desc":   "Bind this session to a proactive delivery target",
	},
	"pt-BR": {
		"menu.footer":         "Use /menu ou /m para mostrar esta lista novamente.",
		"feishu.menu.title":   "Menu rápido",
		"feishu.menu.hint":    "Escolha um comando abaixo ou digite diretamente no chat.",
		"menu.title":          "Comandos do PicoClaw",
		"menu.header":         "Comandos:",
		"help.header":         "Comandos disponíveis:",
		"usage.prefix":        "Uso: ",
		"unknown.option":      "Opção desconhecida: %s. Uso: %s",
		"unavailable":         "Comando indisponível no contexto atual.",
		"command.direct_only": "Este comando está disponível apenas em chats privados.", //nolint:misspell
		"no.commands":         "Nenhum comando disponível.",
		"session.header":      "Sessões:",
		"session.empty":       "Nenhuma sessão encontrada.",
		"session.bound":       "Este chat agora está vinculado à sessão %s.",
		"session.hint":        "Use /session <id> para vincular este chat.",
		"session.more":        "... e mais %d",
		"session.messages":    " (%d mensagens)",
		"session.bind_failed": "Falha ao vincular a sessão: %s",
		"guard.tool_markup":   "A saída da chamada de ferramenta foi ocultada. Consulte o log da sessão.",
		"queue.receipt":       "Na fila. Vou processar após a tarefa atual.",
		"voice.fallback_file": "A voz excedeu 60 segundos ou falhou; enviada como arquivo.",
		"pairing.dm_prompt":   "Este chat privado ainda não foi autorizado, portanto sua mensagem não foi processada.\n\nCódigo de pareamento: %s\n\nEnvie este código ao administrador para aprová-lo no painel Web (Canais -> %s -> Pareamento) em até 15 minutos. Após a aprovação, reenvie sua mensagem para começar a conversar.",
		"cmd.start.desc":      "Iniciar o bot",
		"cmd.help.desc":       "Mostrar esta mensagem de ajuda",
		"cmd.stop.desc":       "Parar a tarefa atual",
		"cmd.show.desc":       "Mostrar a configuração atual",
		"cmd.list.desc":       "Listar opções disponíveis",
		"cmd.use.desc":        "Forçar uma habilidade instalada para uma solicitação",
		"cmd.btw.desc":        "Fazer uma pergunta paralela sem alterar o histórico",
		"cmd.switch.desc":     "Alternar modelo",
		"cmd.check.desc":      "Verificar disponibilidade do canal",
		"cmd.clear.desc":      "Limpar o histórico do chat",
		"cmd.context.desc":    "Mostrar uso do contexto da sessão atual",
		"cmd.subagents.desc":  "Mostrar subagentes em execução e árvore de tarefas",
		"cmd.reload.desc":     "Recarregar o arquivo de configuração",
		"cmd.new.desc":        "Iniciar uma nova sessão",
		"cmd.status.desc":     "Mostrar status do bot, modelo, sessão e tarefa",
		"cmd.version.desc":    "Mostrar a versão atual do PicoClaw",
		"cmd.model.desc":      "Listar ou alternar o modelo da sessão atual",
		"cmd.reasoning.desc":  "Mostrar configurações de raciocínio do modelo",
		"cmd.compact.desc":    "Compactar o contexto da sessão atual",
		"cmd.session.desc":    "Listar sessões ou vincular este chat a uma",
		"cmd.workspace.desc":  "Listar ou alternar o workspace do agente",
		"cmd.history.desc":    "Mostrar mensagens recentes da sessão atual",
		"cmd.steer.desc":      "Adicionar uma instrução à tarefa em execução",
		"cmd.batch.desc":      "Iniciar a coleta de até 10 mensagens de texto (chats privados)",
		"cmd.send.desc":       "Enviar as mensagens em lote coletadas",
		"cmd.cancel.desc":     "Cancelar a entrada em lote e descartar as mensagens",
		"cmd.menu.desc":       "Mostrar o menu de comandos",
		"cmd.permission.desc": "Mostrar o modelo de permissões deste chat",
		"cmd.delivery.desc":   "Vincular esta sessão a um destino de entrega proativa",
	},
	"bn-IN": {
		"menu.footer":         "এই তালিকা আবার দেখতে /menu বা /m ব্যবহার করুন।",
		"feishu.menu.title":   "দ্রুত মেনু",
		"feishu.menu.hint":    "নিচের কমান্ড বেছে নিন, অথবা সরাসরি চ্যাটে টাইপ করুন।",
		"menu.title":          "PicoClaw কমান্ড",
		"menu.header":         "কমান্ড:",
		"help.header":         "উপলব্ধ কমান্ড:",
		"usage.prefix":        "ব্যবহার: ",
		"unknown.option":      "অজানা অপশন: %s। ব্যবহার: %s",
		"unavailable":         "বর্তমান প্রসঙ্গে কমান্ডটি উপলব্ধ নয়।",
		"command.direct_only": "এই কমান্ডটি শুধুমাত্র ব্যক্তিগত চ্যাটে উপলব্ধ।",
		"no.commands":         "কোনো কমান্ড উপলব্ধ নেই।",
		"session.header":      "সেশন:",
		"session.empty":       "কোনো সেশন পাওয়া যায়নি।",
		"session.bound":       "এই চ্যাট এখন সেশন %s-এ বাঁধা।",
		"session.hint":        "এই চ্যাট বাঁধতে /session <id> ব্যবহার করুন।",
		"session.more":        "... আরও %d",
		"session.messages":    " (%d বার্তা)",
		"session.bind_failed": "সেশন বাঁধতে ব্যর্থ: %s",
		"guard.tool_markup":   "টুল কলের আউটপুট লুকানো হয়েছে। সেশন লগ দেখুন।",
		"queue.receipt":       "সারিতে রাখা হয়েছে। বর্তমান কাজ শেষ হলে প্রক্রিয়া করব।",
		"voice.fallback_file": "ভয়েস ৬০ সেকেন্ড ছাড়িয়েছে বা এনকোড ব্যর্থ; ফাইল হিসেবে পাঠানো হয়েছে।",
		"pairing.dm_prompt":   "এই ব্যক্তিগত চ্যাটটি এখনো অনুমোদিত নয়, তাই আপনার বার্তা প্রক্রিয়া করা হয়নি।\n\nপেয়ারিং কোড: %s\n\nঅনুগ্রহ করে এই কোডটি অ্যাডমিনিস্ট্রেটরকে দিন যাতে তিনি ১৫ মিনিটের মধ্যে ওয়েব ড্যাশবোর্ডে (চ্যানেল -> %s -> পেয়ারিং) অনুমোদন করতে পারেন। অনুমোদনের পর কথা শুরু করতে বার্তাটি আবার পাঠান।",
		"cmd.start.desc":      "বট শুরু করুন",
		"cmd.help.desc":       "এই সহায়তা বার্তা দেখান",
		"cmd.stop.desc":       "বর্তমান কাজ বন্ধ করুন",
		"cmd.show.desc":       "বর্তমান কনফিগারেশন দেখান",
		"cmd.list.desc":       "উপলব্ধ বিকল্পগুলি তালিকা করুন",
		"cmd.use.desc":        "একটি অনুরোধের জন্য নির্দিষ্ট ইনস্টল করা স্কিল ব্যবহার করুন",
		"cmd.btw.desc":        "সেশন ইতিহাস না বদলে একটি পার্শ্ব প্রশ্ন করুন",
		"cmd.switch.desc":     "মডেল পরিবর্তন করুন",
		"cmd.check.desc":      "চ্যানেলের উপলব্ধতা পরীক্ষা করুন",
		"cmd.clear.desc":      "চ্যাট ইতিহাস মুছুন",
		"cmd.context.desc":    "বর্তমান সেশনের কনটেক্সট ব্যবহার দেখান",
		"cmd.subagents.desc":  "চলমান সাবএজেন্ট ও কাজের গাছ দেখান",
		"cmd.reload.desc":     "কনফিগারেশন ফাইল পুনরায় লোড করুন",
		"cmd.new.desc":        "নতুন সেশন শুরু করুন",
		"cmd.status.desc":     "বট, মডেল, সেশন ও কাজের অবস্থা দেখান",
		"cmd.version.desc":    "চলমান PicoClaw সংস্করণ দেখান",
		"cmd.model.desc":      "বর্তমান সেশনের মডেল তালিকা বা পরিবর্তন করুন",
		"cmd.reasoning.desc":  "মডেলের যুক্তি সেটিংস দেখান",
		"cmd.compact.desc":    "বর্তমান সেশনের কনটেক্সট সংকুচিত করুন",
		"cmd.session.desc":    "সেশন তালিকা করুন বা এই চ্যাটকে একটি সেশনে বাঁধুন",
		"cmd.workspace.desc":  "এজেন্ট ওয়ার্কস্পেস তালিকা বা পরিবর্তন করুন",
		"cmd.history.desc":    "বর্তমান সেশনের সাম্প্রতিক বার্তা দেখান",
		"cmd.steer.desc":      "চলমান কাজে একটি নির্দেশ যোগ করুন",
		"cmd.batch.desc":      "সর্বোচ্চ ১০টি টেক্সট বার্তা সংগ্রহ শুরু করুন (প্রাইভেট চ্যাট)",
		"cmd.send.desc":       "সংগ্রহ করা ব্যাচ বার্তা জমা দিন",
		"cmd.cancel.desc":     "ব্যাচ ইনপুট বাতিল করে সংগ্রহ করা বার্তা ফেলুন",
		"cmd.menu.desc":       "কমান্ড মেনু দেখান",
		"cmd.permission.desc": "এই চ্যাটের অনুমতি মডেল দেখান",
		"cmd.delivery.desc":   "এই সেশনকে সক্রিয় ডেলিভারি লক্ষ্যে বাঁধুন",
	},
	"cs": {
		"menu.footer":         "Pomocí /menu nebo /m zobrazíte tento seznam znovu.",
		"feishu.menu.title":   "Rychlé menu",
		"feishu.menu.hint":    "Vyberte příkaz níže nebo jej zadejte přímo do chatu.",
		"menu.title":          "Příkazy PicoClaw",
		"menu.header":         "Příkazy:",
		"help.header":         "Dostupné příkazy:",
		"usage.prefix":        "Použití: ",
		"unknown.option":      "Neznámá volba: %s. Použití: %s",
		"unavailable":         "Příkaz není v aktuálním kontextu dostupný.",
		"command.direct_only": "Tento příkaz je dostupný pouze v soukromých chatech.",
		"no.commands":         "Nejsou dostupné žádné příkazy.",
		"session.header":      "Relace:",
		"session.empty":       "Nebyly nalezeny žádné relace.",
		"session.bound":       "Tento chat je nyní připojen k relaci %s.",
		"session.hint":        "Připojte tento chat pomocí /session <id>.",
		"session.more":        "... a další %d",
		"session.messages":    " (%d zpráv)",
		"session.bind_failed": "Připojení relace se nezdařilo: %s",
		"guard.tool_markup":   "Výstup volání nástroje byl skryt. Podrobnosti najdete v logu relace.",
		"queue.receipt":       "Zařazeno do fronty. Zpracuji po dokončení aktuální úlohy.",
		"voice.fallback_file": "Hlas přesáhl 60 sekund nebo selhalo kódování; odesláno jako soubor.",
		"pairing.dm_prompt":   "Tento soukromý chat ještě není autorizován, takže vaše zpráva nebyla zpracována.\n\nPárovací kód: %s\n\nPošlete prosím tento kód správci, aby jej do 15 minut schválil ve webovém rozhraní (Kanály -> %s -> Párování). Po schválení odešlete zprávu znovu a můžete začít chatovat.",
		"cmd.start.desc":      "Spustit bota",
		"cmd.help.desc":       "Zobrazit tuto nápovědu",
		"cmd.stop.desc":       "Zastavit aktuální úlohu",
		"cmd.show.desc":       "Zobrazit aktuální konfiguraci",
		"cmd.list.desc":       "Vypsat dostupné možnosti",
		"cmd.use.desc":        "Vynutit konkrétní nainstalovanou dovednost pro jeden požadavek",
		"cmd.btw.desc":        "Položit vedlejší otázku bez změny historie relace",
		"cmd.switch.desc":     "Přepnout model",
		"cmd.check.desc":      "Zkontrolovat dostupnost kanálu",
		"cmd.clear.desc":      "Vymazat historii chatu",
		"cmd.context.desc":    "Zobrazit využití kontextu aktuální relace",
		"cmd.subagents.desc":  "Zobrazit běžící subagenty a strom úloh",
		"cmd.reload.desc":     "Znovu načíst konfigurační soubor",
		"cmd.new.desc":        "Zahájit novou relaci",
		"cmd.status.desc":     "Zobrazit stav bota, modelu, relace a úlohy",
		"cmd.version.desc":    "Zobrazit běžící verzi PicoClaw",
		"cmd.model.desc":      "Vypsat nebo přepnout model aktuální relace",
		"cmd.reasoning.desc":  "Zobrazit nastavení uvažování modelu",
		"cmd.compact.desc":    "Zkomprimovat kontext aktuální relace",
		"cmd.session.desc":    "Vypsat relace nebo připojit tento chat k relaci",
		"cmd.workspace.desc":  "Vypsat nebo přepnout pracovní prostor agenta",
		"cmd.history.desc":    "Zobrazit nedávné zprávy aktuální relace",
		"cmd.steer.desc":      "Přidat instrukci k běžící úloze",
		"cmd.batch.desc":      "Zahájit sběr až 10 textových zpráv (soukromé chaty)",
		"cmd.send.desc":       "Odeslat shromážděné dávkové zprávy",
		"cmd.cancel.desc":     "Zrušit dávkový vstup a zahodit shromážděné zprávy",
		"cmd.menu.desc":       "Zobrazit nabídku příkazů",
		"cmd.permission.desc": "Zobrazit model oprávnění tohoto chatu",
		"cmd.delivery.desc":   "Připojit tuto relaci k cíli proaktivního doručení",
	},
}
