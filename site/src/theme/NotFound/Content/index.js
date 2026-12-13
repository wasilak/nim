import React from 'react';
import Link from '@docusaurus/Link';
import {Unicorn, Kudos, MASCOT} from '@site/src/components/Mascot';

// Swizzled 404 body: the page is gone, the mascot explains why.
export default function NotFoundContent() {
  return (
    <main className="container margin-vert--xl" style={{textAlign: 'center'}}>
      <Unicorn />
      <h1 className="nim-rainbow">404: not declared</h1>
      <pre style={{display: 'inline-block', textAlign: 'left'}}>{`$ nim why this-page
✗ not found in any manifest
  It was removed from config, so nim removed it from disk.
  Clean removals work. ${MASCOT} approves.`}</pre>
      <p>
        <Link to="/">Back home</Link> · <Link to="/docs">Docs</Link>
      </p>
      <div style={{maxWidth: 720, margin: "0 auto"}}>
        <Kudos />
      </div>
    </main>
  );
}
