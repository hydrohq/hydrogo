import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const pkgRoot = path.resolve(__dirname, '..');
const distDir = path.join(pkgRoot, 'dist');

// Strict floors after Wave 4 max-out (funcs 98.9% macOS, bytes 90.1% macOS with Linux Node 22 headroom).
const MIN_TOTAL_COVERAGE = Number(process.env.CLIENT_MIN_COVERAGE || '87');
const MIN_TOTAL_FN_COVERAGE = Number(process.env.CLIENT_MIN_FN_COVERAGE || '95');

const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'hydrogo-client-v8-'));
try {
  const result = spawnSync(process.execPath, [path.join(__dirname, 'client-contract.mjs')], {
    cwd: pkgRoot,
    env: { ...process.env, NODE_V8_COVERAGE: tmpDir },
    stdio: 'inherit',
  });
  if (result.status !== 0) {
    process.exit(result.status ?? 1);
  }

  const fileMaps = new Map(); // filePath -> { functions, bytes, coveredBytes }
  // Seed every built dist/*.js (excluding demo/index) so unexecuted modules report 0%.
  for (const name of fs.readdirSync(distDir)) {
    if (!name.endsWith('.js') || name === 'demo.js' || name === 'index.js') continue;
    const rel = `dist/${name}`;
    const source = fs.readFileSync(path.join(distDir, name), 'utf8');
    const totalBytes = Buffer.byteLength(source, 'utf8');
    fileMaps.set(rel, { functions: new Map(), bytes: totalBytes, coveredBytes: new Uint8Array(totalBytes) });
  }
  for (const name of fs.readdirSync(tmpDir)) {
    if (!name.endsWith('.json')) continue;
    const raw = JSON.parse(fs.readFileSync(path.join(tmpDir, name), 'utf8'));
    for (const entry of raw.result || []) {
      if (!entry.url || !entry.url.startsWith('file://')) continue;
      const filePath = fileURLToPath(entry.url);
      if (!filePath.startsWith(distDir + path.sep) || !filePath.endsWith('.js')) continue;
      const rel = path.relative(pkgRoot, filePath).replaceAll(path.sep, '/');
      if (rel === 'dist/demo.js' || rel === 'dist/index.js') continue;

      if (!fileMaps.has(rel)) fileMaps.set(rel, { functions: new Map(), bytes: 0, coveredBytes: new Uint8Array(0) });
      const info = fileMaps.get(rel);
      const source = fs.readFileSync(filePath, 'utf8');
      const totalBytes = Buffer.byteLength(source, 'utf8');
      if (info.bytes === 0) {
        info.bytes = totalBytes;
        info.coveredBytes = new Uint8Array(totalBytes);
      }
      for (const fn of entry.functions || []) {
        const key = `${fn.functionName || '<anon>'}:${fn.ranges?.[0]?.startOffset ?? 0}:${fn.ranges?.[0]?.endOffset ?? 0}`;
        const prev = info.functions.get(key) || { hit: false };
        for (const r of fn.ranges || []) {
          if (r.count > 0) {
            prev.hit = true;
            const start = Math.max(0, Math.min(totalBytes, r.startOffset));
            const end = Math.max(start, Math.min(totalBytes, r.endOffset));
            // For nested V8 block ranges, mark covered byte offsets only when count > 0 on non-root blocks,
            // and let zero-count inner ranges clear coverage below.
            if (fn.isBlockCoverage || r.startOffset !== 0 || r.endOffset !== totalBytes) {
              info.coveredBytes.fill(1, start, end);
            }
          }
        }
        // Apply zero-count inner ranges to compute accurate block coverage.
        if (fn.isBlockCoverage) {
          const sorted = [...(fn.ranges || [])].sort((a, b) => (b.endOffset - b.startOffset) - (a.endOffset - a.startOffset));
          for (const r of sorted) {
            const start = Math.max(0, Math.min(totalBytes, r.startOffset));
            const end = Math.max(start, Math.min(totalBytes, r.endOffset));
            if (r.count === 0) {
              info.coveredBytes.fill(0, start, end);
            } else {
              info.coveredBytes.fill(1, start, end);
            }
          }
        }
        info.functions.set(key, prev);
      }
    }
  }

  let totalFns = 0;
  let hitFns = 0;
  let totalBytes = 0;
  let hitBytes = 0;
  console.log('\n@hydrohq/client V8 coverage:');
  for (const rel of [...fileMaps.keys()].sort()) {
    const info = fileMaps.get(rel);
    const fnCount = info.functions.size;
    const fnHit = [...info.functions.values()].filter((v) => v.hit).length;
    let bHit = 0;
    for (let i = 0; i < info.coveredBytes.length; i++) bHit += info.coveredBytes[i];
    const fnPct = fnCount > 0 ? (fnHit * 100) / fnCount : 100;
    const bytePct = info.bytes > 0 ? (bHit * 100) / info.bytes : 100;
    totalFns += fnCount;
    hitFns += fnHit;
    totalBytes += info.bytes;
    hitBytes += bHit;
    console.log(`  ${rel.padEnd(28)} funcs ${fnPct.toFixed(1)}% (${fnHit}/${fnCount})  bytes ${bytePct.toFixed(1)}%`);
  }

  const totalFnPct = totalFns > 0 ? (hitFns * 100) / totalFns : 0;
  const totalBytePct = totalBytes > 0 ? (hitBytes * 100) / totalBytes : 0;
  console.log(`TOTAL: funcs ${totalFnPct.toFixed(1)}% (${hitFns}/${totalFns}, floor ${MIN_TOTAL_FN_COVERAGE.toFixed(1)}%)  bytes ${totalBytePct.toFixed(1)}% (floor ${MIN_TOTAL_COVERAGE.toFixed(1)}%)`);

  if (totalBytes === 0) {
    console.error('client coverage: no V8 coverage entries captured for dist/*.js');
    process.exit(1);
  }
  if (totalBytePct + 1e-9 < MIN_TOTAL_COVERAGE) {
    console.error(`client coverage: bytes ${totalBytePct.toFixed(1)}% is below floor ${MIN_TOTAL_COVERAGE.toFixed(1)}%`);
    process.exit(1);
  }
  if (totalFnPct + 1e-9 < MIN_TOTAL_FN_COVERAGE) {
    console.error(`client coverage: funcs ${totalFnPct.toFixed(1)}% is below floor ${MIN_TOTAL_FN_COVERAGE.toFixed(1)}%`);
    process.exit(1);
  }
} finally {
  fs.rmSync(tmpDir, { recursive: true, force: true });
}
