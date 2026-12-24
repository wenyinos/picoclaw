import React from 'react';
import clsx from 'clsx';
import useDocusaurusContext from '@docusaurus/useDocusaurusContext';
import Layout from '@theme/Layout';
import Link from '@docusaurus/Link';
import Translate from '@docusaurus/Translate';
import styles from './index.module.css';

const REPO_URL = 'https://github.com/wenyinos/picoclaw';

const stats = [
  {
    value: '1.2.6',
    labelId: 'homepage.stat.version',
    label: 'Current stable',
  },
  {
    value: 'v4',
    labelId: 'homepage.stat.schema',
    label: 'Memory schema',
  },
  {
    value: '6',
    labelId: 'homepage.stat.layers',
    label: 'Memory layers',
  },
  {
    value: '20+',
    labelId: 'homepage.stat.channels',
    label: 'Channel types',
  },
];

const releaseHighlights = [
  {
    number: '01',
    titleId: 'release.backup-verified.title',
    title: 'Image generation',
    bodyId: 'release.backup-verified.body',
    body: 'generate_image creates 1-4 images via TeleAI Xing-Image2.0 with 7 aspect ratios and 4 quality tiers, disabled by default and private-only. Provider base URL, paths, model, task ID and timeouts are editable on the dashboard Media & Speech page.',
  },
  {
    number: '02',
    titleId: 'release.full-migration.title',
    title: 'Speech transcription',
    bodyId: 'release.full-migration.body',
    body: 'transcribe_audio converts public audio URLs or workspace files to text via TeleAI Xing-Audio4.0, with hotwords, smart polish, speaker separation and dialect translation. It prefers the explicit provider for inbound auto-transcription while keeping legacy voice.model_name ASR.',
  },
  {
    number: '03',
    titleId: 'release.restore-safety.title',
    title: 'Credentials & local bridge',
    bodyId: 'release.restore-safety.body',
    body: 'API keys and App IDs stay in .security.yml; GET returns only api_key_set/app_id_set. Local audio is exposed through a random 30-minute /api/asr-media/{token} route when public_base_url is configured. Default total timeout is 600s (60-1800).',
  },
  {
    number: '04',
    titleId: 'release.backup-policy.title',
    title: 'Boundaries unchanged',
    bodyId: 'release.backup-policy.body',
    body: 'Both tools are disabled by default and private-only, with blocked states requires_image_provider / requires_asr_provider until a key is configured. Streaming ASR is not wired yet. Schema v4/config v3 stay unchanged with no new Go or frontend dependencies.',
  },
];

const memoryGuarantees = [
  {
    icon: '🗂️',
    titleId: 'memory.domains.title',
    title: 'Ownership domains',
    bodyId: 'memory.domains.body',
    body: 'Every entry carries a domain_id. Exact dedupe, near-duplicate merging and scalar replacement never cross domains, and migration keeps old rows in an isolated legacy_unassigned domain.',
  },
  {
    icon: '🔐',
    titleId: 'memory.ledger.title',
    title: 'Independent forget ledger',
    bodyId: 'memory.ledger.body',
    body: 'Forget writes an HMAC selector and target manifest to forget-ledger.db before the main database changes. The ledger stores no text and fails closed when its identity is missing or damaged.',
  },
  {
    icon: '🧾',
    titleId: 'memory.receipts.title',
    title: 'Per-backend receipts',
    bodyId: 'memory.receipts.body',
    body: 'JSONL and Seahorse cleanup record removed, verified_absent, unavailable or outcome_unknown per locator. A missing receipt or removed=0 is never treated as proof of completion.',
  },
  {
    icon: '🛡️',
    titleId: 'memory.egress.title',
    title: 'Send-point egress gate',
    bodyId: 'memory.egress.body',
    body: 'When allowed_chat_recipients is set, every actual provider call must match: primary, fallback, retry, streaming, /btw, subagents and background summaries. Denial is non-retryable.',
  },
  {
    icon: '🚦',
    titleId: 'memory.recovery.title',
    title: 'Fail-closed recovery gate',
    bodyId: 'memory.recovery.body',
    body: 'Pending or blocked intents and unresolved cleanup make long-term memory unavailable instead of silently serving stale state. Ordinary chat can continue without memory while you repair it.',
  },
  {
    icon: '🔎',
    titleId: 'memory.visibility.title',
    title: 'Visibility before LIMIT',
    bodyId: 'memory.visibility.body',
    body: 'Status, domain, realm, audience and TTL filters run in SQL before the candidate limit, including FTS and LIKE paths. Group and public chats only see realm=real and never private memories.',
  },
];

const features = [
  {
    icon: '🪶',
    titleId: 'feature.binary.title',
    title: 'Single Go binary',
    bodyId: 'feature.binary.body',
    body: 'Runs on x86_64, ARM64, ARMv7, RISC-V and LoongArch with Linux, macOS, Windows, Android/Termux and Docker. No external database server is required.',
  },
  {
    icon: '💬',
    titleId: 'feature.channels.title',
    title: 'Chat apps you already use',
    bodyId: 'feature.channels.body',
    body: 'Telegram, Discord, Slack, Feishu, WeCom, WeChat, QQ, DingTalk, LINE, IRC, MQTT, VK, DeltaChat and the native Pico WebSocket UI, with QQ MP3 voice, Weixin MP3 file delivery and five-language command menus.',
  },
  {
    icon: '🔌',
    titleId: 'feature.providers.title',
    title: 'Provider catalog',
    bodyId: 'feature.providers.body',
    body: 'OpenAI-compatible APIs, Anthropic, Gemini, Bedrock, Azure, and local runtimes, with fallback chains and a light model for side questions.',
  },
  {
    icon: '🧰',
    titleId: 'feature.tools.title',
    title: 'Tools and automation',
    bodyId: 'feature.tools.body',
    body: 'Files, shell, web search and fetch, messaging, media, MCP servers, skills, cron jobs, heartbeat tasks, hooks and async sub-agents.',
  },
  {
    icon: '📦',
    titleId: 'feature.portable.title',
    title: 'Portable workspace',
    bodyId: 'feature.portable.body',
    body: 'The workspace contains no machine-specific absolute paths. Stop the process, keep memory.db and forget-ledger.db together, and move the directory to another machine.',
  },
  {
    icon: '📊',
    titleId: 'feature.dashboard.title',
    title: 'Companion dashboard',
    bodyId: 'feature.dashboard.body',
    body: 'The launcher includes /memory for overview, search, review, relationship and persona editing, settings, migration, repair and the 0.7.26 upgrade wizard.',
  },
];

function Stat({ value, label, labelId }) {
  return (
    <div className={styles.statItem}>
      <span className={styles.statValue}>{value}</span>
      <span className={styles.statLabel}>
        <Translate id={labelId}>{label}</Translate>
      </span>
    </div>
  );
}

function HighlightCard({ number, title, body, titleId, bodyId }) {
  return (
    <article className={styles.highlightCard}>
      <span className={styles.cardNumber}>{number}</span>
      <h3>
        <Translate id={titleId}>{title}</Translate>
      </h3>
      <p>
        <Translate id={bodyId}>{body}</Translate>
      </p>
    </article>
  );
}

function GuaranteeCard({ icon, title, body, titleId, bodyId }) {
  return (
    <article className={styles.guaranteeCard}>
      <div className={styles.cardIcon} aria-hidden="true">
        {icon}
      </div>
      <h3>
        <Translate id={titleId}>{title}</Translate>
      </h3>
      <p>
        <Translate id={bodyId}>{body}</Translate>
      </p>
    </article>
  );
}

function Home() {
  const { siteConfig } = useDocusaurusContext();
  return (
    <Layout
      title={siteConfig.title}
      description="PicoClaw 1.2.6: optional generate_image (TeleAI Xing-Image2.0) and transcribe_audio (TeleAI Xing-Audio4.0) tools, disabled by default and private-only, with editable provider settings in the dashboard, .security.yml credentials, 600s default timeout and a signed local-audio bridge; plus the 1.2.5 CLI tools and 1.2.0 security/performance baseline. Schema v4 and config schema v3 unchanged."
    >
      <header className={clsx('hero hero--primary', styles.heroBanner)}>
        <div className="container">
          <p className={styles.versionBadge}>
            <span className={styles.versionDot} aria-hidden="true" />
            <Translate id="homepage.badge">v1.2.6 · Current stable</Translate>
          </p>
          <h1 className={styles.heroTitle}>
            <Translate id="homepage.title">PicoClaw</Translate>
          </h1>
          <p className={styles.heroSubtitle}>
            <Translate id="homepage.subtitle">
              A personal AI assistant that remembers — governed SQLite memory,
              a portable workspace, and one self-hosted Go binary.
            </Translate>
          </p>
          <div className={styles.statsBar}>
            {stats.map((item) => (
              <Stat key={item.labelId} {...item} />
            ))}
          </div>
          <div className={styles.buttons}>
            <Link
              className="button button--secondary button--lg"
              to="/docs/getting-started"
            >
              <Translate id="homepage.getStarted">Get started</Translate>
            </Link>
            <Link
              className="button button--outline button--secondary button--lg"
              to="/docs/memory"
            >
              <Translate id="homepage.memory">Long-term memory</Translate>
            </Link>
            <Link
              className="button button--outline button--secondary button--lg"
              to={REPO_URL}
            >
              GitHub
            </Link>
          </div>
        </div>
      </header>

      <main>
        <section className={styles.releaseSection}>
          <div className="container">
            <div className={styles.sectionHeader}>
              <span className={styles.sectionKicker}>
                <Translate id="release.kicker">Release focus</Translate>
              </span>
              <h2>
                <Translate id="release.title">New in 1.2.6</Translate>
              </h2>
              <p>
                <Translate id="release.subtitle">
                  1.2.6 adds optional generate_image and transcribe_audio
                  tools backed by TeleAI Xing-Image2.0 and Xing-Audio4.0. Both
                  are disabled by default and private-only; provider settings
                  stay editable in the dashboard, credentials live in
                  .security.yml, and local audio transcription uses a
                  short-lived signed bridge. Memory schema v4 and config schema
                  v3 are unchanged; no migration is required and existing
                  config.json files load directly.
                </Translate>
              </p>
            </div>
            <div className={styles.highlightGrid}>
              {releaseHighlights.map((item) => (
                <HighlightCard key={item.number} {...item} />
              ))}
            </div>
          </div>
        </section>

        <section className={styles.memorySection}>
          <div className="container">
            <div className={styles.sectionHeader}>
              <span className={styles.sectionKicker}>
                <Translate id="memory.kicker">The 0.7 line</Translate>
              </span>
              <h2>
                <Translate id="memory.title">
                  Memory that is governed, not guessed
                </Translate>
              </h2>
              <p>
                <Translate id="memory.subtitle">
                  Schema v4 keeps long-term facts in SQLite, separates real
                  facts from role-play, and makes forgetting, recovery and
                  outbound use explicit, auditable operations.
                </Translate>
              </p>
            </div>
            <div className={styles.guaranteeGrid}>
              {memoryGuarantees.map((item) => (
                <GuaranteeCard key={item.titleId} {...item} />
              ))}
            </div>
            <div className={styles.memoryLinks}>
              <Link className="button button--primary button--md" to="/docs/memory">
                <Translate id="memory.cta.guide">Read the memory guide</Translate>
              </Link>
              <Link
                className="button button--outline button--primary button--md"
                to="/docs/memory-schema-v4"
              >
                <Translate id="memory.cta.schema">Schema v4 and migration</Translate>
              </Link>
            </div>
          </div>
        </section>

        <section className={styles.featuresSection}>
          <div className="container">
            <div className={styles.sectionHeader}>
              <h2>
                <Translate id="feature.title">Everything else you need</Translate>
              </h2>
            </div>
            <div className={styles.featureGrid}>
              {features.map((item) => (
                <GuaranteeCard key={item.titleId} {...item} />
              ))}
            </div>
          </div>
        </section>

        <section className={styles.quickStartSection}>
          <div className="container">
            <div className={styles.quickStartGrid}>
              <div>
                <span className={styles.sectionKicker}>
                  <Translate id="quickstart.kicker">Two commands</Translate>
                </span>
                <h2>
                  <Translate id="quickstart.title">Run it locally</Translate>
                </h2>
                <p>
                  <Translate id="quickstart.body">
                    Create a workspace, then start the gateway. The optional
                    desktop launcher adds the Web UI and the /memory dashboard.
                  </Translate>
                </p>
                <Link
                  className="button button--primary button--lg"
                  to="/docs/getting-started"
                >
                  <Translate id="quickstart.cta">Installation guide</Translate>
                </Link>
              </div>
              <pre className={styles.codeBlock}>
                <code>{`picoclaw onboard
picoclaw gateway

# optional desktop UI
picoclaw-launcher`}</code>
              </pre>
            </div>
          </div>
        </section>

        <section className={styles.community}>
          <div className="container">
            <h2>
              <Translate id="community.title">Project links</Translate>
            </h2>
            <p className={styles.communityText}>
              <Translate id="community.body">
                This documentation site follows the wenyinos/picoclaw fork and
                the 1.2.6 release. The upstream project is sipeed/picoclaw.
              </Translate>
            </p>
            <div className={styles.communityLinks}>
              <Link className="button button--outline button--primary button--md" to={REPO_URL}>
                GitHub
              </Link>
              <Link
                className="button button--outline button--primary button--md"
                to={`${REPO_URL}/issues`}
              >
                <Translate id="community.issues">Issues</Translate>
              </Link>
              <Link
                className="button button--outline button--primary button--md"
                to={`${REPO_URL}/releases`}
              >
                <Translate id="community.releases">Releases</Translate>
              </Link>
              <Link
                className="button button--outline button--primary button--md"
                to="https://github.com/sipeed/picoclaw"
              >
                <Translate id="community.upstream">Upstream project</Translate>
              </Link>
            </div>
          </div>
        </section>
      </main>
    </Layout>
  );
}

export default Home;
