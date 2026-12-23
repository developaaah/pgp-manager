export function modalDialog(node, onClose) {
  const handleNativeClose = () => onClose(node)
  node.showModal()
  node.addEventListener('close', handleNativeClose)
  return {
    destroy() {
      node.removeEventListener('close', handleNativeClose)
      if (node.open) node.close()
    }
  }
}
