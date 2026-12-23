<script>
  import { GetCachedPassphrase, HasCachedPassphrase } from '../../wailsjs/go/main/App'
  import PassphraseModal from './PassphraseModal.svelte'

  let open = false
  let keyLabel = ''
  let confirmLabel = ''
  let resolvePassphrase = null

  // Resolves to null when the user cancels.
  export function ask(label, action) {
    return new Promise(resolve => {
      keyLabel = label
      confirmLabel = action
      resolvePassphrase = resolve
      open = true
    })
  }

  export async function askUnlessCached(fingerprint, label, action) {
    if (await HasCachedPassphrase(fingerprint)) return GetCachedPassphrase(fingerprint)
    return ask(label, action)
  }

  function answer(passphrase) {
    open = false
    resolvePassphrase?.(passphrase)
    resolvePassphrase = null
  }
</script>

<PassphraseModal
  bind:open
  {keyLabel}
  {confirmLabel}
  allowEmpty={true}
  on:confirm={(e) => answer(e.detail.passphrase)}
  on:close={() => answer(null)}
/>
