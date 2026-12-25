// What runs on the browser's sound thread (ADR-421): the processors of package
// webaudio, whose Go half gives and takes the samples in messages.

// Output plays blocks of samples, each from a frame of the context's clock on,
// which the page's thread chose. Its messages:
//
//	a buffer        a block: the frame and its length n as two float64, and n
//	                float32 for each channel. It goes back once it was heard.
//	{cut: frame}    what was given from that frame on is not to be heard.
//	{gain, now}     the volume to go to, at once or in 10 ms.
//	{end}           the stream was closed.
registerProcessor('tela-output', class extends AudioWorkletProcessor {
	constructor() {
		super();
		this.queue = [];
		this.next = 0;
		this.level = this.goal = 1;
		this.step = this.left = 0;
		// A page that is late is heard without a click: the last sample
		// fades out, and the next ones fade in.
		this.fade = sampleRate / 200;
		this.last = [];
		this.fall = this.rise = 0;
		this.port.onmessage = ({ data: m }) => {
			const q = this.queue;
			if (m.byteLength) {
				const [at, n] = new Float64Array(m, 0, 2);
				q.push({ at, n, end: at + n, buffer: m, data: new Float32Array(m, 16) });
			} else if ('cut' in m) {
				while (q.length && q[q.length - 1].at >= m.cut) q.pop();
				const b = q[q.length - 1];
				if (b) {
					b.end = Math.min(b.end, m.cut);
					b.cut = true;
				}
			} else if ('gain' in m) {
				this.goal = m.gain;
				this.left = m.now ? 1 : Math.ceil(sampleRate / 100);
				this.step = (this.goal - this.level) / this.left;
			} else {
				this.end = true;
			}
		};
	}

	// heard ends the block b, which the next one may not follow.
	heard(b) {
		if (!b.cut && this.queue[0]?.at != b.end) {
			this.last = [];
			for (let i = b.n - 1; i < b.data.length && this.last.length < this.channels; i += b.n) this.last.push(b.data[i]);
			this.fall = this.rise = this.fade;
		}
		this.port.postMessage(b.buffer, [b.buffer]);
	}

	process(_, [out]) {
		const q = this.queue;
		// Chromium leaves currentFrame as it was for a call now and then, when
		// the page's thread is in the middle of a change of the graph: the clock
		// went on.
		const now = Math.max(currentFrame, this.next);
		this.next = now + out[0].length;
		this.channels = out.length;
		if (!q.length && !this.fall && !this.left) return !this.end;
		for (let i = 0; i < out[0].length; i++) {
			const frame = now + i;
			while (q.length && q[0].end <= frame) this.heard(q.shift());
			if (this.left) this.level = --this.left ? this.level + this.step : this.goal;
			const b = q.length && q[0].at <= frame ? q[0] : null;
			if (b && b != this.now) {
				this.now = b;
				// The first of a sound came late too: it begins inside a wave.
				if (b.at < frame && !this.rise) this.rise = this.fade;
			}
			if (b && this.rise) this.rise--;
			if (this.fall) this.fall--;
			const gain = this.level * (1 - this.rise / this.fade);
			for (let c = 0; c < out.length; c++) {
				let v = b ? b.data[c * b.n + frame - b.at] * gain : 0;
				if (this.fall) v += this.last[c] * this.level * this.fall / this.fade;
				out[c][i] = v;
			}
		}
		return !this.end;
	}
});

// Input sends what it captures, interleaved, in buffers of a number of frames.
// What the page is late for waits in its queue of messages. A message ends it.
registerProcessor('tela-input', class extends AudioWorkletProcessor {
	constructor({ processorOptions: { frames, channels } }) {
		super();
		this.channels = channels;
		this.size = frames * channels;
		this.data = new Float32Array(this.size);
		this.at = 0;
		this.port.onmessage = () => { this.end = true; };
	}

	process([input]) {
		if (this.end) return false;
		for (let i = 0; i < 128; i++) {
			for (let c = 0; c < this.channels; c++) this.data[this.at++] = input[c]?.[i] ?? 0;
			if (this.at == this.size) {
				this.port.postMessage(this.data.buffer, [this.data.buffer]);
				this.data = new Float32Array(this.size);
				this.at = 0;
			}
		}
		return true;
	}
});
