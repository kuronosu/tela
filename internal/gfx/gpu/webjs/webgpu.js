// The JavaScript half of the WebGPU device (webgpu_js.go): it opens a device
// and executes the commands that the Go half encodes, so that a frame
// crosses between the two once, whatever it draws. It decides nothing: which
// textures exist, what they hold and what a batch reads is the Go half's.
//
// An expression, whose value is a function (webjs.go).
({ code, force, power, changed }) => {
	const T = globalThis;
	const none = 0, ramps = 1, coverage = 2, sprites = 3; // the textures of group 0, by slot
	const formats = ['rgba8unorm', 'rgba16float', 'r8unorm', 'rg8unorm'];
	let dev, queue, info, limit, preferred;
	let error = ''; // why nothing more can be drawn
	let blind = false; // and no other device would do
	let layout0, layout1, pipe, pipes = [], blits = {}, module = {};
	let buffers = [], textures = [], groups = [], surfaces = [], group0, uniform;
	let staging = new Uint8Array(1 << 16), words = new Int32Array(staging.buffer);
	let reader; // what read reads through

	const fail = (why) => {
		if (error) return;
		error = why || 'unknown error';
		changed();
	};

	const ask = async () => {
		const gpu = navigator.gpu;
		if (!gpu) throw Error(T.isSecureContext === false ? 'WebGPU needs a secure page (https, or localhost)' : 'the browser has no WebGPU');
		// A browser that just started may answer the first request with none.
		const adapter = await gpu.requestAdapter({ powerPreference: power }) ?? await gpu.requestAdapter();
		if (!adapter) throw Error('the browser gives no GPU adapter');
		// The limits every device has are enough: textures of 8192 pixels, 8
		// storage buffers in a shader.
		return [adapter, await adapter.requestDevice()];
	};

	// open opens the device: before it returns, when the page's loader asked
	// for one while the program was on its way (internal/webdist).
	const open = async () => {
		const early = T.telaDevice;
		T.telaDevice = null;
		const [adapter, device] = early?.now ?? await early ?? await ask();
		dev = device;
		info = adapter.info ?? {};
		if (!force && (info.isFallbackAdapter ?? adapter.isFallbackAdapter ?? info.architecture == 'swiftshader')) error = 'software';
		if (error) { // or closed meanwhile
			dev.destroy();
			throw Error(error);
		}
		queue = dev.queue;
		limit = dev.limits.maxTextureDimension2D;
		dev.lost.then((l) => fail(l.message || 'the device was lost (' + l.reason + ')'));
		dev.onuncapturederror = (e) => fail(e.error.message);
		preferred = navigator.gpu.getPreferredCanvasFormat();
		start();
		check();
	};

	// check finds out whether a canvas shows what the device draws. It may stay
	// empty, without an error, where the browser composes the page with
	// another GPU or API than the device's. Until the pipelines are compiled
	// the answer would hold up the program, so it comes after.
	const check = async () => {
		create(none, 1, 1, 0, 0);
		queue.writeTexture({ texture: textures[none].t }, new Uint8Array([255, 128, 64, 255]), {}, [1, 1]);
		await queue.onSubmittedWorkDone();
		if (error || read(none, 0, 0, 1, 1)[0].slice(0, 3).join() == '255,128,64') return;
		// Nothing comes back from a device just lost either, which says so in
		// a moment.
		await new Promise((ok) => setTimeout(ok, 200));
		if (error) return;
		blind = true;
		fail('the browser does not show what the GPU draws');
	};

	const start = () => {
		for (const k in code) module[k] = dev.createShaderModule({ code: code[k] });
		const F = GPUShaderStage.FRAGMENT, VF = F | GPUShaderStage.VERTEX;
		const storage = (binding, visibility = F) => ({ binding, visibility, buffer: { type: 'read-only-storage' } });
		const texture = (binding, viewDimension = '2d') => ({ binding, visibility: F, texture: { sampleType: 'unfilterable-float', viewDimension } });
		layout0 = dev.createBindGroupLayout({ entries: [storage(0, VF), storage(1), texture(2), texture(3, '2d-array'), texture(4, '2d-array'),
			storage(5), storage(6), { binding: 7, visibility: VF, buffer: { hasDynamicOffset: true, minBindingSize: 16 } }] });
		layout1 = dev.createBindGroupLayout({ entries: [texture(0), texture(1), texture(2)] });
		const layout = dev.createPipelineLayout({ bindGroupLayouts: [layout0, layout1] });
		const over = { srcFactor: 'one', dstFactor: 'one-minus-src-alpha' };
		// In the order of the Go half's pipe constants: the shader, whether it
		// blends, the format.
		const recipes = [['quad', 1], ['quad'], ['filter'], ['plain', 1], ['plain'], ['filter', 0, 1]].map(([name, blend, wide]) => ({
			layout,
			vertex: { module: module.vertex },
			fragment: { module: module[name], targets: [{ format: formats[wide ?? 0], blend: blend ? { color: over, alpha: over } : undefined }] },
			primitive: { topology: 'triangle-strip' },
		}));
		// The browser compiles a pipeline when it gets to it, and the frames
		// after wait. So the two that every frame needs come first, and the
		// others are compiled beside them, by threads of its own; one that a
		// frame needs before is compiled then.
		pipe = (i) => pipes[i] ??= dev.createRenderPipeline(recipes[i]);
		pipe(0);
		pipe(3);
		blit(preferred);
		recipes.forEach((r, i) => pipes[i] ?? dev.createRenderPipelineAsync(r).then((p) => pipes[i] ??= p, () => {}));
		uniform = dev.limits.minUniformBufferOffsetAlignment;
	};

	// blit is the pipeline that copies a texture to a target of a format, by
	// a triangle over it. Its instance index says from which pixel, and
	// whether the alpha is copied to every channel.
	const blit = (format) => blits[format] ??= dev.createRenderPipeline({
		layout: 'auto', vertex: { module: module.blit }, fragment: { module: module.blit, targets: [{ format }] },
	});
	const copy = (encoder, from, view, format, first) => {
		const p = blit(format);
		const pass = encoder.beginRenderPass({ colorAttachments: [{ view, loadOp: 'clear', storeOp: 'store' }] });
		pass.setPipeline(p);
		pass.setBindGroup(0, dev.createBindGroup({ layout: p.getBindGroupLayout(0), entries: [{ binding: 0, resource: from.view }] }));
		pass.draw(3, 1, 0, first);
		pass.end();
	};

	// buffer makes buffer i hold size bytes; the last one has the uniforms.
	const buffer = (i, size) => {
		const b = buffers[i];
		if (b && b.size >= size) return b;
		b?.destroy();
		group0 = null;
		let n = 4096;
		while (n < size) n *= 2;
		return buffers[i] = dev.createBuffer({ size: n, usage: GPUBufferUsage.COPY_DST | (i == 4 ? GPUBufferUsage.UNIFORM : GPUBufferUsage.STORAGE) });
	};
	const bind0 = () => dev.createBindGroup({ layout: layout0, entries: [
		...[0, 1, 5, 6].map((binding, i) => ({ binding, resource: { buffer: buffer(i, 1) } })),
		...[ramps, coverage, sprites].map((slot, i) => ({ binding: 2 + i, resource: textures[slot].view })),
		{ binding: 7, resource: { buffer: buffer(4, 1), size: 16 } }] });

	// create makes the texture of a slot; layers is 0 for one that is not an
	// array.
	const create = (slot, width, height, layers, format) => {
		const t = dev.createTexture({ size: [width, height, layers || 1], format: formats[format],
			usage: 7 | (format < 2 ? 16 : 0) }); // copies both ways, a binding, and a target
		textures[slot] = { t, view: t.createView({ dimension: layers ? '2d-array' : '2d' }) };
		if (slot <= sprites) group0 = null;
	};

	// run executes the commands from a word of the staging array on, which
	// the Go half's op constants describe, and submits what they record. It
	// returns 1 when nothing can be drawn any more (error says why).
	const run = (at) => {
		if (error) return 1;
		const w = words;
		let encoder, pass;
		const end = () => { pass?.end(); pass = null; };
		const submit = () => {
			end();
			if (encoder) queue.submit([encoder.finish()]);
			encoder = null;
		};
		for (;;) switch (w[at++]) {
			case 0: // end
				submit();
				return error ? 1 : 0;
			case 1: { // buffer, offset, size
				queue.writeBuffer(buffer(w[at], w[at + 2]), 0, staging, w[at + 1], w[at + 2]);
				at += 3;
				break;
			}
			case 2: // new texture: slot, width, height, layers, format
				create(w[at], w[at + 1], w[at + 2], w[at + 3], w[at + 4]);
				at += 5;
				break;
			case 3: // destroy texture: slot
				submit(); // what was recorded may use it
				textures[w[at]].t.destroy();
				textures[w[at++]] = null;
				break;
			case 4: // write: slot, layer, x, y, width, height, offset, bytes per row
				submit(); // the draws before it read the old pixels
				queue.writeTexture({ texture: textures[w[at]].t, origin: [w[at + 2], w[at + 3], w[at + 1]] }, staging,
					{ offset: w[at + 6], bytesPerRow: w[at + 7] }, [w[at + 4], w[at + 5]]);
				at += 8;
				break;
			case 5: // copy: from slot, x, y, to slot, x, y, width, height, layers
				end();
				encoder ??= dev.createCommandEncoder();
				encoder.copyTextureToTexture({ texture: textures[w[at]].t, origin: [w[at + 1], w[at + 2]] },
					{ texture: textures[w[at + 3]].t, origin: [w[at + 4], w[at + 5]] }, [w[at + 6], w[at + 7], w[at + 8]]);
				at += 9;
				break;
			case 6: { // pass: slot, the uniforms' index, whether it is cleared, and its color, RGBA8
				end();
				encoder ??= dev.createCommandEncoder();
				const c = w[at + 3], ch = (n) => (c >>> n & 255) / 255;
				pass = encoder.beginRenderPass({ colorAttachments: [{ view: textures[w[at]].view, storeOp: 'store',
					loadOp: w[at + 2] ? 'clear' : 'load', clearValue: [ch(0), ch(8), ch(16), ch(24)] }] });
				pass.setBindGroup(0, group0 ??= bind0(), [w[at + 1] * uniform]);
				at += 4;
				break;
			}
			case 7: // pipeline
				pass.setPipeline(pipe(w[at++]));
				break;
			case 8: // new group: its place, and the slots of its textures
				groups[w[at]] = dev.createBindGroup({ layout: layout1, entries: [1, 2, 3].map((i) => ({ binding: i - 1, resource: textures[w[at + i]].view })) });
				at += 4;
				break;
			case 9: // group
				pass.setBindGroup(1, groups[w[at++]]);
				break;
			case 10: // scissor: x, y, width, height
				pass.setScissorRect(w[at], w[at + 1], w[at + 2], w[at + 3]);
				at += 4;
				break;
			case 11: // draw: first instance, count
				pass.draw(4, w[at + 1], 0, w[at]);
				at += 2;
				break;
			case 12: // move a texture: from slot, to slot
				textures[w[at + 1]] = textures[w[at]];
				textures[w[at]] = group0 = null;
				at += 2;
				break;
			case 13: { // present: surface, slot
				const s = surfaces[w[at]], from = textures[w[at + 1]], { width, height } = from.t;
				if (s.canvas.width != width) s.canvas.width = width; // which empties it, even to the same
				if (s.canvas.height != height) s.canvas.height = height;
				end();
				encoder ??= dev.createCommandEncoder();
				copy(encoder, from, s.getCurrentTexture().createView(), preferred, 0);
				at += 2;
				break;
			}
			default:
				fail('unknown command ' + w[at - 1]);
				return 1;
		}
	};

	// read returns the colors, and then the alphas, of a rectangle of a
	// texture, now: through a canvas, whose pixels a 2D context reads
	// without a turn of the event loop. Both are drawn opaque, so that no
	// canvas multiplies them.
	const read = (slot, x, y, width, height) => {
		if (!reader) {
			reader = { canvas: new OffscreenCanvas(1, 1), flat: new OffscreenCanvas(1, 1) };
			reader.gpu = reader.canvas.getContext('webgpu');
			reader.c2d = reader.flat.getContext('2d', { willReadFrequently: true, alpha: false });
			reader.gpu.configure({ device: dev, format: formats[0], alphaMode: 'opaque' });
		}
		const { canvas, flat, gpu, c2d } = reader;
		canvas.width = flat.width = width;
		canvas.height = flat.height = height;
		return [0, 1].map((alpha) => {
			const encoder = dev.createCommandEncoder();
			copy(encoder, textures[slot], gpu.getCurrentTexture().createView(), formats[0], x | y << 14 | alpha << 28);
			queue.submit([encoder.finish()]);
			c2d.drawImage(canvas, 0, 0);
			return c2d.getImageData(0, 0, width, height).data;
		});
	};

	return {
		open,
		get error() { return error; },
		get why() { return Error(error); },
		get blind() { return blind; },
		get ready() { return !!uniform; },
		get info() { return [info.vendor, info.architecture, info.device, info.description].filter(Boolean).join(' ') || 'WebGPU'; },
		get limit() { return limit; },
		get uniform() { return uniform; },
		// room returns a staging array of at least size bytes.
		room: (size) => {
			if (staging.length < size) {
				let n = staging.length;
				while (n < size) n *= 2;
				staging = new Uint8Array(n);
				words = new Int32Array(staging.buffer);
			}
			return staging;
		},
		run,
		// write writes pixels to a texture past the commands, for those of
		// images.
		write: (slot, pixels, x, y, width, height, bytesPerRow) =>
			queue.writeTexture({ texture: textures[slot].t, origin: [x, y] }, pixels, { bytesPerRow }, [width, height]),
		// surface makes a canvas one that textures are presented on, and
		// returns its number. Its content does not last from one present to
		// the next, so each is whole.
		surface: (canvas) => {
			const c = canvas.getContext('webgpu');
			c.configure({ device: dev, format: preferred, alphaMode: 'opaque' });
			let i = surfaces.indexOf(null);
			if (i < 0) i = surfaces.length;
			surfaces[i] = c;
			return i;
		},
		drop: (i) => {
			surfaces[i].unconfigure();
			surfaces[i] = null;
		},
		read,
		// rest gives up what only saves an allocation.
		rest: () => {
			reader = null;
			if (staging.length > 1 << 20) {
				staging = new Uint8Array(1 << 16);
				words = new Int32Array(staging.buffer);
			}
		},
		close: () => {
			error ||= 'closed';
			dev?.destroy();
		},
	};
}
