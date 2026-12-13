import React, {useEffect, useState} from 'react';
import Link from '@docusaurus/Link';
import Layout from '@theme/Layout';
import CodeBlock from '@theme/CodeBlock';
import kudos from '@site/src/data/kudos.json';
import styles from './index.module.css';

// Original art, rendered by Unicorn().
const UNICORN = [
  "                          *",
  "              *          /",
  "                        //",
  "                       //       *",
  "             ,,,  /\\  //",
  "          ,;;;;;;/  \\//__",
  "        ,;;;;;;;;        `--.__",
  "       ;;;;;;;;;;    @         `-._",
  "      ;;;;;;;;;;;                  `.",
  "     ;;;;;;;;;;;;|                   )",
  "    ;;;;;;;;;;;;;|             ,  _.-'",
  "   ;;;;;;;;;;;;;;\\        __.---'",
  "  ;;;;;;;;;;;;;;;;\\      /",
  " ;;;;;;;;;;;;;;;;;;|     |          *",
  ";;;;;;;;;;;;;;;;;;;|     |",
].join('\n');

function Unicorn() {
  // * is a sparkle, runs of ; are the rainbow mane.
  const parts = UNICORN.split(/(\*|;+)/);
  return (
    <pre className={styles.unicorn} aria-label="a pink ASCII unicorn">
      {parts.map((p, i) =>
        p === '*' ? (
          <span key={i} className="nim-sparkle">✦</span>
        ) : p.startsWith(';') ? (
          <span key={i} className="nim-rainbow">{p}</span>
        ) : (
          p
        ),
      )}
    </pre>
  );
}

function Kudos() {
  const [i, setI] = useState(0);
  // Random pick after hydration, so the server HTML matches the first render.
  useEffect(() => setI(Math.floor(Math.random() * kudos.length)), []);
  const k = kudos[i];
  return (
    <div>
      <div className={styles.kudos} onClick={() => setI((i + 1) % kudos.length)}>
        <div className={`${styles.kudosTitle} nim-rainbow`}>{k.title}</div>
        {k.body}
      </div>
      <div className={styles.hint}>
        what nim plan says when there is nothing to do · click for another ({kudos.length} in total)
      </div>
    </div>
  );
}

const FEATURES = [
  ['Plan, then apply', 'See every change before it happens. Files, packages, casks, taps, repos, macOS defaults, launch agents.'],
  ['Clean removals', 'Delete it from the YAML and nim removes it from the machine. State tracking makes that safe.'],
  ['Profiles from facts', 'Hostname, MDM enrollment and your own checks pick work or private. `nim whoami` explains why.'],
  ['Templates', 'Go templates with Sprig, values and facts. Generators turn one manifest into many.'],
  ['nim capture', 'Edited a file by hand? Copy it back into the repo, even when the source is a template.'],
  ['fzf built in', '`nim apply -t <TAB>` or `-i` to pick targets. Nothing extra to install.'],
];

export default function Home() {
  return (
    <Layout title="Dotfiles with plan & apply" description="Declarative dotfiles and machine setup, Terraform style.">
      <header className={styles.hero}>
        <Unicorn />
        <h1 className={`${styles.title} nim-rainbow`}>nim</h1>
        <p className={styles.tagline}>
          Terraform-style plan &amp; apply for your dotfiles. With clean removals.
          <span className="nim-cursor" />
        </p>
        <div className={styles.buttons}>
          <Link className="button button--primary button--lg" to="/docs">Get started</Link>
          <Link className="button button--secondary button--outline button--lg" to="/docs/reference/kinds">Manifest reference</Link>
        </div>
      </header>
      <main>
        <section className={styles.section}>
          <CodeBlock language="bash">{`brew install wasilak/tap/nim-cli
nim init
nim plan
nim apply --confirm`}</CodeBlock>
        </section>
        <section className={styles.section}>
          <div className={styles.grid}>
            {FEATURES.map(([title, body]) => (
              <div key={title} className={styles.box}>
                <h3>{title}</h3>
                <p>{body.split('`').map((t, j) => (j % 2 ? <code key={j}>{t}</code> : t))}</p>
              </div>
            ))}
          </div>
        </section>
        <section className={styles.section}>
          <Kudos />
        </section>
      </main>
    </Layout>
  );
}
