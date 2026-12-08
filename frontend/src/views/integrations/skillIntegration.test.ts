import assert from 'node:assert/strict'
import test from 'node:test'
import { resolveSkillApiBaseUrl, skillDownloadUrl } from './skillIntegration'

test('skill download and API examples use the actual backend including proxy prefixes', () => {
  for (const [base, origin, expected] of [
    ['https://api.example.com/api/v1/', 'https://ui.example.com', 'https://api.example.com/api/v1'],
    ['/app/gamelib/api/v1', 'https://kb.example.com', 'https://kb.example.com/app/gamelib/api/v1'],
    ['http://127.0.0.1:19321/api/v1', 'wails://wails.localhost', 'http://127.0.0.1:19321/api/v1'],
  ]) {
    assert.equal(resolveSkillApiBaseUrl(base!, origin!), expected)
    assert.equal(skillDownloadUrl(base!, origin!), `${expected}/downloads/gamelib-skill.zip`)
  }
})

test('unresolved desktop origins never produce a broken download URL', () => {
  for (const origin of ['null', 'wails://wails.localhost']) {
    assert.equal(resolveSkillApiBaseUrl('/api/v1', origin), '')
    assert.equal(skillDownloadUrl('/api/v1', origin), '')
  }
})
