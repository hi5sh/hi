// The microphone of Talk, in the sound's own thread: what it hears, as
// 16-bit PCM at 16 kHz, in pieces of 40 ms.
const RATE = 16000, PIECE = 640;
registerProcessor("hi-talk-mic", class extends AudioWorkletProcessor {
  constructor() {
    super();
    this.step = sampleRate / RATE;
    this.sum = 0; this.has = 0;
    this.out = new Int16Array(PIECE); this.at = 0;
  }
  // Each sample is the mean of what falls in its time, so no high tones
  // fold down into the voice.
  process([input]) {
    const from = input[0];
    if (!from) return true;
    for (let value of from) {
      let part = 1;
      while (this.has + part >= this.step) {
        const take = this.step - this.has;
        const mean = Math.max(-1, Math.min(1, (this.sum + value * take) / this.step));
        this.out[this.at++] = mean * 32767;
        this.sum = 0; this.has = 0; part -= take;
        if (this.at === PIECE) { this.port.postMessage(this.out.buffer, [this.out.buffer]); this.out = new Int16Array(PIECE); this.at = 0; }
        if (part <= 1e-9) { part = 0; break; }
      }
      this.sum += value * part; this.has += part;
    }
    return true;
  }
});
