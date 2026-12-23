export function shortFingerprint(fingerprint) {
  return fingerprint ? '…' + fingerprint.slice(-8).toUpperCase() : ''
}
