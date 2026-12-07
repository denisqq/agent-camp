#!/usr/bin/env node
// Keep each verified release outside npm's disposable cache. Existing MCP
// launchers retain their version while a new installation is activated.
'use strict'
const fs = require('fs')
const path = require('path')
const { spawnSync } = require('child_process')
const { version } = require('../package.json')
const { binaryNames, vendorDir, installDir } = require('../lib/platform')
const root = path.join(__dirname, '..')
const vendor = vendorDir(root, process.platform, process.arch)
if (!vendor) {
  console.error(`agent-camp: unsupported platform ${process.platform}-${process.arch}`)
  process.exit(1)
}
const binaries = binaryNames(process.platform)
const args = process.argv.slice(2)
const applying = args[0] === 'apply-update'
const activatedPath = path.join(installDir(), 'active-release')
const versionPattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$/

function activeRelease() {
  try {
    const saved = fs.readFileSync(activatedPath, 'utf8').trim()
    if (versionPattern.test(saved)) return saved
  } catch (err) {
    if (err.code !== 'ENOENT') throw err
  }
  return version
}

function compareVersions(left, right) {
  const [, ...a] = versionPattern.exec(left)
  const [, ...b] = versionPattern.exec(right)
  for (let i = 0; i < 3; i++) {
    if (a[i] !== b[i]) return BigInt(a[i]) > BigInt(b[i]) ? 1 : -1
  }
  if (a[3] === b[3]) return 0
  if (a[3] === undefined || b[3] === undefined) return a[3] === undefined ? 1 : -1
  const preA = a[3].split('.')
  const preB = b[3].split('.')
  for (let i = 0; i < Math.min(preA.length, preB.length); i++) {
    if (preA[i] === preB[i]) continue
    const numericA = /^\d+$/.test(preA[i])
    const numericB = /^\d+$/.test(preB[i])
    if (numericA && numericB) return BigInt(preA[i]) < BigInt(preB[i]) ? -1 : 1
    if (numericA !== numericB) return numericA ? -1 : 1
    return preA[i] < preB[i] ? -1 : 1
  }
  return Math.sign(preA.length - preB.length)
}

const complete = (base) => binaries.every((b) => {
  try { return fs.statSync(path.join(base, b)).isFile() } catch { return false }
})
try {
  const active = activeRelease()
  if (applying) {
    const source = (process.env.CAMP_UPDATE_FROM_VERSION || '').replace(/^v/, '')
    const current = versionPattern.test(source) && compareVersions(source, active) > 0 ? source : active
    if (compareVersions(version, current) < 0) {
      throw new Error(`activation would downgrade Camp from ${current} to ${version}`)
    }
  }
  const activeDir = path.join(installDir(), active)
  const dir = !applying && compareVersions(active, version) > 0 && complete(activeDir)
    ? activeDir
    : path.join(installDir(), version)
  if (!complete(dir)) {
    if (!complete(vendor)) {
      const result = require('./install').install(root, process.platform, process.arch, (m) => console.error('agent-camp: ' + m))
      if (result.error) throw new Error(result.error)
    }
    fs.mkdirSync(installDir(), { recursive: true })
    const stage = fs.mkdtempSync(path.join(installDir(), '.install-'))
    try {
      for (const b of binaries) {
        fs.copyFileSync(path.join(vendor, b), path.join(stage, b))
        fs.chmodSync(path.join(stage, b), 0o755)
      }
      try {
        fs.renameSync(stage, dir)
      } catch (err) {
        if (!['EEXIST', 'ENOTEMPTY'].includes(err.code)) throw err
        // Repair missing files without removing an executable another process
        // may be using. Hard links publish complete staged files atomically;
        // concurrent repairers can safely find a file already installed.
        for (const b of binaries) {
          try { fs.linkSync(path.join(stage, b), path.join(dir, b)) } catch (linkErr) {
            if (linkErr.code !== 'EEXIST') throw linkErr
          }
        }
        if (!complete(dir)) throw err
      }
    } finally { fs.rmSync(stage, { recursive: true, force: true }) }
  }
  const result = spawnSync(path.join(dir, binaries[0]), args, { stdio: 'inherit', env: process.env })
  if (result.error) throw result.error
  if (applying && result.status === 0) {
    const marker = fs.mkdtempSync(path.join(installDir(), '.activate-'))
    try {
      const file = path.join(marker, 'version')
      fs.writeFileSync(file, version + '\n', { mode: 0o600 })
      fs.renameSync(file, activatedPath)
    } finally { fs.rmSync(marker, { recursive: true, force: true }) }
    console.log(`Camp ${version} is active.`)
  }
  process.exit(result.status === null ? 1 : result.status)
} catch (err) {
  console.error('agent-camp: ' + err.message)
  process.exit(1)
}
