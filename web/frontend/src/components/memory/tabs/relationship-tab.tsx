import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import {
  type CompanionMoodState,
  type MemoryDomain,
  type Persona,
  type RelationshipEvidence,
  type RelationshipStageCandidate,
  type RelationshipStageValue,
  type RelationshipValue,
  memoryApi,
} from "@/lib/memory-api"

import { isAbortError, useMemoryT } from "../memory-shared"

const COMPANION_KEYS = new Set([
  "ai_mood",
  "relationship_evidence",
  "relationship_stage",
  "relationship_stage_candidate",
])

function parseRelationshipJSON<T>(raw?: string): T | null {
  if (!raw) return null
  try {
    return JSON.parse(raw) as T
  } catch {
    return null
  }
}

function relationshipStageKey(stage?: string): string {
  switch (stage) {
    case "familiar":
      return "relationship.stage.familiar"
    case "close":
      return "relationship.stage.close"
    case "dependent_risk":
      return "relationship.stage.dependentRisk"
    default:
      return "relationship.stage.acquaintance"
  }
}

export function RelationshipTab({
  onError,
  onNotice,
}: {
  onError: (v: string) => void
  onNotice: (v: string) => void
}) {
  const mt = useMemoryT()
  const [values, setValues] = useState<RelationshipValue[]>([])
  const [key, setKey] = useState("ai_name")
  const [value, setValue] = useState("")
  const [personas, setPersonas] = useState<Persona[]>([])
  const [active, setActive] = useState<Persona | null>(null)
  const [personaName, setPersonaName] = useState("PicoClaw")
  const [personaContent, setPersonaContent] = useState("")
  const [personaRealm, setPersonaRealm] = useState("real")
  const [personaAudience, setPersonaAudience] = useState("private")
  const [personaScope, setPersonaScope] = useState("user")
  const [personaDomain, setPersonaDomain] = useState("")
  const [domains, setDomains] = useState<MemoryDomain[]>([])
  const [stage, setStage] = useState<RelationshipStageValue | null>(null)
  const [candidate, setCandidate] = useState<RelationshipStageCandidate | null>(
    null,
  )
  const [mood, setMood] = useState<CompanionMoodState | null>(null)
  const [evidence, setEvidence] = useState<RelationshipEvidence | null>(null)
  const abortRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)

  const load = useCallback(() => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const seq = ++requestSeqRef.current
    memoryApi
      .relationship(controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        const next = r.values || []
        setValues(next)
        const byKey = new Map(next.map((v) => [v.key, v.value]))
        setStage(
          parseRelationshipJSON<RelationshipStageValue>(
            byKey.get("relationship_stage"),
          ),
        )
        setCandidate(
          parseRelationshipJSON<RelationshipStageCandidate>(
            byKey.get("relationship_stage_candidate"),
          ),
        )
        setMood(parseRelationshipJSON<CompanionMoodState>(byKey.get("ai_mood")))
        setEvidence(
          parseRelationshipJSON<RelationshipEvidence>(
            byKey.get("relationship_evidence"),
          ),
        )
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== requestSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
    memoryApi
      .domains(controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setDomains(r.domains || [])
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== requestSeqRef.current
        ) {
          return
        }
        setDomains([])
      })
    memoryApi
      .persona(controller.signal)
      .then((r) => {
        if (controller.signal.aborted || seq !== requestSeqRef.current) return
        setPersonas(r.personas || [])
        setActive(r.active)
        if (r.active) {
          setPersonaName(r.active.name)
          setPersonaContent(r.active.content)
          setPersonaRealm(r.active.realm || "real")
          setPersonaAudience(r.active.audience || "private")
          setPersonaScope(r.active.scope || "user")
          setPersonaDomain(r.active.domain_id || "")
        }
      })
      .catch((e: unknown) => {
        if (
          isAbortError(e) ||
          controller.signal.aborted ||
          seq !== requestSeqRef.current
        ) {
          return
        }
        onError((e as Error).message)
      })
  }, [onError])

  useEffect(() => {
    load()
    return () => {
      abortRef.current?.abort()
    }
  }, [load])

  const updateStage = (action: Promise<unknown>) => {
    action
      .then(() => {
        onNotice(mt("relationship.stageUpdated"))
        load()
      })
      .catch((e: Error) => onError(e.message))
  }
  const userValues = values.filter((v) => !COMPANION_KEYS.has(v.key))

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <div className="flex flex-col gap-3 rounded-lg border p-4 lg:col-span-2">
        <h2 className="text-sm font-semibold">
          {mt("relationship.stageTitle")}
        </h2>
        <p className="text-sm">
          {mt("relationship.stageCurrent", {
            stage: mt(relationshipStageKey(stage?.stage)),
          })}
        </p>
        {stage?.stage === "dependent_risk" && (
          <p className="text-xs text-amber-700">
            {mt("relationship.protectiveHint")}
          </p>
        )}
        {candidate && !candidate.rejected_at && (
          <div className="rounded-md border border-amber-500/40 bg-amber-500/10 p-2 text-xs">
            <p>
              {mt("relationship.stageCandidate", {
                stage: mt(relationshipStageKey(candidate.stage)),
                score: Math.round(candidate.score),
              })}
            </p>
            <div className="mt-2 flex gap-2">
              <Button
                onClick={() =>
                  updateStage(memoryApi.confirmStage(candidate.evaluated_at))
                }
              >
                {mt("relationship.stageConfirm")}
              </Button>
              <Button
                onClick={() =>
                  updateStage(memoryApi.rejectStage(candidate.evaluated_at))
                }
              >
                {mt("relationship.stageReject")}
              </Button>
            </div>
          </div>
        )}
        <div className="flex flex-wrap gap-2">
          <Button onClick={() => updateStage(memoryApi.evaluateStage())}>
            {mt("relationship.stageEvaluate")}
          </Button>
          {stage?.stage === "dependent_risk" && (
            <Button
              onClick={() => updateStage(memoryApi.exitGuard("familiar"))}
            >
              {mt("relationship.exitGuard")}
            </Button>
          )}
          {mood && (
            <Button
              onClick={() =>
                updateStage(memoryApi.deleteRelationshipKey("ai_mood"))
              }
            >
              {mt("relationship.clearMood")}
            </Button>
          )}
        </div>
        <div className="text-muted-foreground flex flex-wrap gap-3 text-xs">
          {mood && (
            <span>
              {mt("relationship.moodLine", {
                valence: mood.valence.toFixed(2),
                energy: mood.energy.toFixed(2),
              })}
            </span>
          )}
          {evidence && (
            <span>
              {mt("relationship.evidenceLine", {
                days: evidence.active_days,
                messages: evidence.message_count,
              })}
            </span>
          )}
        </div>
      </div>
      <div className="flex flex-col gap-3 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">{mt("relationship.title")}</h2>
        <ul className="flex flex-col gap-2 text-sm">
          {userValues.map((v) => (
            <li key={v.key} className="flex justify-between border-b pb-1">
              <span className="text-muted-foreground">{v.key}</span>
              <span>{v.value}</span>
            </li>
          ))}
          {userValues.length === 0 && (
            <li className="text-muted-foreground">
              {mt("relationship.empty")}
            </li>
          )}
        </ul>
        <div className="mt-2 flex gap-2">
          <Input
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={mt("relationship.keyPlaceholder")}
          />
          <Input
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder={mt("relationship.valuePlaceholder")}
          />
          <Button
            onClick={() =>
              memoryApi
                .setRelationship(key, value)
                .then(() => {
                  setValue("")
                  onNotice(mt("relationship.updated"))
                  load()
                })
                .catch((e: Error) => onError(e.message))
            }
          >
            {mt("common.save")}
          </Button>
        </div>
      </div>

      <div className="flex flex-col gap-3 rounded-lg border p-4">
        <h2 className="text-sm font-semibold">
          {mt("relationship.personaTitle")}
        </h2>
        <Input
          value={personaName}
          onChange={(e) => setPersonaName(e.target.value)}
        />
        <Textarea
          value={personaContent}
          onChange={(e) => setPersonaContent(e.target.value)}
          className="min-h-48"
          placeholder={mt("relationship.personaPlaceholder")}
        />
        <div className="grid grid-cols-3 gap-2">
          <label className="text-muted-foreground text-xs">
            realm
            <select
              className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
              value={personaRealm}
              onChange={(e) => setPersonaRealm(e.target.value)}
            >
              <option value="real">real</option>
              <option value="fictional">fictional</option>
              <option value="work">work</option>
            </select>
          </label>
          <label className="text-muted-foreground text-xs">
            audience
            <select
              className="text-foreground mt-1 h-9 w-full rounded-md border bg-transparent px-2 text-sm"
              value={personaAudience}
              onChange={(e) => setPersonaAudience(e.target.value)}
            >
              <option value="private">private</option>
              <option value="all">all</option>
            </select>
          </label>
          <label className="text-muted-foreground text-xs">
            scope
            <Input
              className="mt-1"
              value={personaScope}
              onChange={(e) => setPersonaScope(e.target.value)}
            />
          </label>
        </div>
        <label className="text-sm">
          {mt("relationship.personaDomain")}
          <select
            className="border-input bg-background mt-1 h-9 w-full rounded-md border px-3 text-sm"
            value={personaDomain}
            onChange={(e) => setPersonaDomain(e.target.value)}
          >
            <option value="">{mt("relationship.personaDomainDefault")}</option>
            {domains.map((d) => (
              <option key={d.domain_id} value={d.domain_id}>
                {d.domain_id}
              </option>
            ))}
          </select>
        </label>
        <div className="flex gap-2">
          <Button
            onClick={() =>
              memoryApi
                .savePersona(
                  personaName,
                  personaContent,
                  true,
                  personaRealm,
                  personaAudience,
                  personaScope,
                  personaDomain,
                )
                .then(() => {
                  onNotice(mt("relationship.personaSaved"))
                  load()
                })
                .catch((e: Error) => onError(e.message))
            }
          >
            {mt("relationship.saveEnable")}
          </Button>
          {active && (
            <span className="text-muted-foreground self-center text-xs">
              {mt("relationship.currentVersion", {
                version: active.version,
              })}
            </span>
          )}
        </div>
        {personas.length > 1 && (
          <div className="text-muted-foreground text-xs">
            {mt("relationship.historyVersions", {
              versions: personas.map((p) => `v${p.version}`).join(", "),
            })}
          </div>
        )}
      </div>
    </div>
  )
}
