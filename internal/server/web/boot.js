// Go runtime bootstrap only. All application behavior is compiled from Go.
(async () => {
  try {
    const go = new Go();
    const response = await fetch('/ui.wasm', {cache: 'no-store'});
    if (!response.ok) throw new Error('Build ui.wasm with go run ./cmd/release');
    const result = await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    await go.run(result.instance);
  } catch (error) {
    document.getElementById('login-error').textContent = String(error);
  }
})();
