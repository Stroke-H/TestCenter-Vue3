import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import ts from 'typescript'

const source = readFileSync(new URL('../utils/flowHelpers.ts', import.meta.url), 'utf8')
const code = ts.transpileModule(source, {
 compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.ESNext },
}).outputText
const { buildCurlCommand, diagnoseFlowError, formatAdaptiveBody, parseFlowUrl, statusTagType, tryFormatJson } = await import(
 'data:text/javascript;base64,' + Buffer.from(code).toString('base64')
)

test('parseFlowUrl extracts host, pathWithQuery, and queryParams safely', () => {
 const parsed = parseFlowUrl('https://api.example.test:8443/v1/login?app=ios&debug=1')
 assert.equal(parsed.host, 'api.example.test:8443')
 assert.equal(parsed.pathWithQuery, '/v1/login?app=ios&debug=1')
 assert.equal(parsed.isHttps, true)
 assert.deepEqual(parsed.queryParams, [
  { name: 'app', value: 'ios' },
  { name: 'debug', value: '1' },
 ])
})

test('statusTagType and diagnoseFlowError identify TLS/Pinning failures cleanly', () => {
 assert.equal(statusTagType({ id: '1', kind: 'http', method: 'GET', url: '', has_websocket: false, error: 'TLS handshake failed' }), 'danger')
 assert.equal(statusTagType({ id: '2', kind: 'http', method: 'GET', url: '', has_websocket: false, response_status: 200 }), 'success')
 assert.match(diagnoseFlowError('ClientHandshakeException: SSL Pinning / untrusted cert'), /SSL Pinning/)
})

test('tryFormatJson formats valid JSON and leaves plain text untouched', () => {
 const ok = tryFormatJson('{"ok":true,"n":1}')
 assert.equal(ok.isJson, true)
 assert.match(ok.formatted, /\n  "ok": true/)
 const raw = tryFormatJson('plain text response')
 assert.equal(raw.isJson, false)
 assert.equal(raw.formatted, 'plain text response')
})

test('buildCurlCommand quotes shell values and omits transport headers', () => {
 const curl = buildCurlCommand(
  {
   id: 'f1',
   kind: 'http',
   method: 'POST',
   url: "https://api.example.test/items?q=a'b",
   has_websocket: false,
   request_headers: [
    { name: 'Host', value: 'api.example.test' },
    { name: 'Content-Length', value: '12' },
    { name: 'Authorization', value: 'Bearer token' },
   ],
  },
  { text: '{"hello":"world"}', state: 'stored' }
 )
 assert.match(curl, /'POST'/)
 assert.doesNotMatch(curl, /Content-Length/)
 assert.match(curl, /Authorization: Bearer token/)
 assert.match(curl, /--data-raw '\{"hello":"world"\}'/)
})

test('formatAdaptiveBody detects JSON, urlencoded form, and markup safely', () => {
 const json = formatAdaptiveBody('{"code":0,"items":[1,2]}', [{ name: 'Content-Type', value: 'application/json' }], true)
 assert.equal(json.mode, 'json')
 assert.match(json.formatted, /\n  "code": 0/)

 const form = formatAdaptiveBody('drama_id=65738&chapter_id=16&unlock_type=coin', [{ name: 'content-type', value: 'application/x-www-form-urlencoded' }], true)
 assert.equal(form.mode, 'form')
 assert.deepEqual(form.formParams, [
  { name: 'drama_id', value: '65738' },
  { name: 'chapter_id', value: '16' },
  { name: 'unlock_type', value: 'coin' },
 ])

 const html = formatAdaptiveBody('<html><body>hi</body></html>', [{ name: 'Content-Type', value: 'text/html' }], true)
 assert.equal(html.mode, 'markup')
 assert.equal(html.label, 'HTML')
})
