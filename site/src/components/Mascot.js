import React, {useEffect, useState} from 'react';
import kudos from '@site/src/data/kudos.json';
import styles from './Mascot.module.css';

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

export function Unicorn() {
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

export function Kudos() {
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

// The mascot's own plan. Its name is in one place on purpose.
export const MASCOT = 'Glitchy';

export function MascotPlan() {
  return (
    <figure className={styles.plan}>
      <pre>{`$ nim plan -t ManagedUnicorn/${MASCOT.toLowerCase()}
~ ManagedUnicorn/${MASCOT.toLowerCase()}
    + legs: 4                  # .Values.legs was undefined
    ~ horn: wobbly → straight
    ~ face: "@" → "^_^"
    ? sanity: not really found   # nim why sanity: never declared
Plan: +1 to add, ~2 to change, ?1 beyond help

$ nim apply --confirm
✋ not today. ${MASCOT} is fine. Leave him.`}</pre>
      <figcaption>Meet {MASCOT}. He is declared in YAML. He also has drift.</figcaption>
    </figure>
  );
}
