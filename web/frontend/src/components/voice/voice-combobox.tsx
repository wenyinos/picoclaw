import { IconCheck, IconChevronDown } from "@tabler/icons-react"
import { useState } from "react"
import { useTranslation } from "react-i18next"

import type { VoiceProviderVoiceOption } from "@/api/voice"
import { Button } from "@/components/ui/button"
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { cn } from "@/lib/utils"

interface VoiceComboboxProps {
  value: string
  options: VoiceProviderVoiceOption[]
  onChange: (value: string) => void
}

export function VoiceCombobox({
  value,
  options,
  onChange,
}: VoiceComboboxProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState("")
  const selected = options.find((option) => option.id === value)
  const custom = query.trim()
  const canUseCustom =
    custom !== "" && !options.some((option) => option.id === custom)

  const select = (next: string) => {
    onChange(next)
    setOpen(false)
    setQuery("")
  }

  return (
    <Popover
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen)
        if (!nextOpen) setQuery("")
      }}
    >
      <PopoverTrigger asChild>
        <Button
          variant="outline"
          role="combobox"
          aria-expanded={open}
          className="w-full justify-between font-normal"
        >
          <span className="truncate">
            {selected
              ? selected.label
              : value || t("voice.selectVoice", "Select a voice")}
          </span>
          <IconChevronDown className="ml-2 size-4 shrink-0 opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        className="w-[--radix-popover-trigger-width] p-0"
        align="start"
      >
        <Command onValueChange={setQuery}>
          <CommandInput
            placeholder={t(
              "voice.searchVoice",
              "Search or type a custom voice",
            )}
          />
          <CommandList>
            <CommandEmpty>
              {t("voice.noMatchingVoice", "No matching voice")}
            </CommandEmpty>
            <CommandGroup>
              {options.map((option) => (
                <CommandItem
                  key={option.id}
                  value={option.id}
                  keywords={[
                    option.label,
                    option.language || "",
                    option.gender || "",
                  ]}
                  onSelect={() => select(option.id)}
                >
                  <span className="min-w-0 flex-1 truncate">
                    {option.label}
                    {option.language ? ` · ${option.language}` : ""}
                    {option.gender ? ` · ${option.gender}` : ""}
                  </span>
                  <IconCheck
                    className={cn(
                      "ml-2 size-4 shrink-0",
                      option.id === value ? "opacity-100" : "opacity-0",
                    )}
                  />
                </CommandItem>
              ))}
              {canUseCustom && (
                <CommandItem
                  value={`custom:${custom}`}
                  onSelect={() => select(custom)}
                >
                  {t("voice.useCustomVoice", {
                    defaultValue: 'Use custom voice "{{voice}}"',
                    voice: custom,
                  })}
                </CommandItem>
              )}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  )
}
