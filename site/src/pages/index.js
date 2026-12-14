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
    value: '1.1.3',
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
    title: 'Verified memory backups',
    bodyId: 'release.backup-verified.body',
    body: 'One click checkpoints the WAL, snapshots memory.db and forget-ledger.db with VACUUM INTO, writes a manifest with SHA-256 checksums, reads the archive back, and rotates the configured number of copies.',
  },
  {
    number: '02',
    titleId: 'release.full-migration.title',
    title: 'Full installation migration',
    bodyId: 'release.full-migration.body',
    body: 'A full archive adds config.json, .security.yml, launcher auth, model catalogs, home state/skills and the workspace with sessions, personality files, cron and consistent SQLite snapshots. Logs, caches, media and nested backups are excluded.',
  },
  {
    number: '03',
    titleId: 'release.restore-safety.title',
    title: 'Restore without surprises',
    bodyId: 'release.restore-safety.body',
    body: 'Restores are verified and queued, then applied before the store or config opens. Cancellation, rollback copies, stale-ledger refusal, cross-process locking and post-restore recovery health turn a risky operation into an auditable one.',
  },
  {
    number: '04',
    titleId: 'release.backup-policy.title',
    title: 'Backup policy and CLI',
    bodyId: 'release.backup-policy.body',
    body: 'memory.backup_retention, optional scheduled memory backups, owner-only dashboard restores, and CLI commands for backup, list, restore and cancel complete the owner workflow.',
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
      description="PicoClaw 1.1.3: verified memory backups, full installation migration, safe queued restores with health reports, cross-process locking and optional scheduled memory backups."
    >
      <header className={clsx('hero hero--primary', styles.heroBanner)}>
        <div className="container">
          <p className={styles.versionBadge}>
            <span className={styles.versionDot} aria-hidden="true" />
            <Translate id="homepage.badge">v1.1.3 · Current stable</Translate>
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
                <Translate id="release.title">New in 1.1.3</Translate>
              </h2>
              <p>
                <Translate id="release.subtitle">
                  1.1.3 adds verified memory backups and full-installation
                  migration, with cancellable queued restores, rollback copies,
                  post-restore health reports and an owner CLI. Schema v4 and
                  config schema v3 are unchanged.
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
                the 1.1.3 release. The upstream project is sipeed/picoclaw.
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
