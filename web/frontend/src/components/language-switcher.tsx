import { IconLanguage } from "@tabler/icons-react"
import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"

const DASHBOARD_LANGUAGES = [
  { code: "en", label: "English" },
  { code: "pt-BR", label: "Português (Brasil)" },
  { code: "bn-IN", label: "বাংলা" },
  { code: "zh", label: "简体中文" },
  { code: "cs", label: "Čeština" },
] as const

interface LanguageSwitcherProps {
  variant?: "ghost" | "outline"
  size?: "icon" | "icon-sm"
  className?: string
  iconClassName?: string
  align?: "start" | "center" | "end"
}

export function LanguageSwitcher({
  variant = "ghost",
  size = "icon",
  className,
  iconClassName = "size-4.5",
  align = "end",
}: LanguageSwitcherProps) {
  const { i18n, t } = useTranslation()

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant={variant}
          size={size}
          className={className}
          aria-label={t("header.language.label")}
        >
          <IconLanguage className={iconClassName} />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align={align}>
        {DASHBOARD_LANGUAGES.map((lang) => (
          <DropdownMenuItem
            key={lang.code}
            onClick={() => void i18n.changeLanguage(lang.code)}
          >
            {lang.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
