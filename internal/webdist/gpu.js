// Asks for the GPU's device beside the download of the program, whose first
// frame then does not wait for it (internal/gfx/gpu/webjs takes it, ADR-354).
// now is what the promise gives, without a turn of the event loop.
(() => {
	const p = window.telaDevice = navigator.gpu?.requestAdapter().then(async (a) => p.now = [a, await a.requestDevice()]).catch(() => {});
})();
