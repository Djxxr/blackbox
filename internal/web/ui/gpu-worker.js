// Loads the GPU and checks that it computes the same thing every time. It runs in a separate thread,
// so the window doesn't freeze, and the test goes on also when it is minimized.

const SIZE = 1024;
const SMALL = 32; // this many points come back for comparison
const TARGET_MS = 14; // a longer frame could block the desktop or cause a driver reset
const TELL_MS = 1000;

const VERTEX = `#version 300 es
void main() { gl_Position = vec4(gl_VertexID == 1 ? 3.0 : -1.0, gl_VertexID == 2 ? 3.0 : -1.0, 0.0, 1.0); }`;

// Integers have exactly one right result in WebGL, and floating point numbers add heat.
const WORK = `#version 300 es
precision highp float; precision highp int; precision highp usampler2D;
uniform int rounds; uniform usampler2D before;
out uvec4 result;
void main() {
  uvec4 a = uvec4(uvec2(gl_FragCoord.xy), 0x9e3779b9u, 0x85ebca6bu) * 0x9e3779b1u + 1u;
  vec4 f = vec4(gl_FragCoord.xy, gl_FragCoord.yx) / 1024.0 - 0.5;
  for (int i = 0; i < rounds; i++) {
    a = (a ^ (a >> 15)) * 0x2c1b3c6du + a.yzwx;
    a ^= texelFetch(before, ivec2(a.xy & 1023u), 0);
    f = f * f - 1.9;
    f = f.yzwx * f.yzwx - 1.9;
  }
  a.w ^= uint(dot(f, f) > 1.0e30); // the result doesn't depend on this number, but the card has to compute it
  result = a;
}`;

const FOLD = `#version 300 es
precision highp float; precision highp int; precision highp usampler2D;
uniform usampler2D frame;
out uvec4 result;
void main() {
  ivec2 corner = ivec2(gl_FragCoord.xy) * ${SIZE / SMALL};
  uvec4 sum = uvec4(0u);
  for (int y = 0; y < ${SIZE / SMALL}; y++) for (int x = 0; x < ${SIZE / SMALL}; x++)
    sum = sum * 31u + texelFetch(frame, corner + ivec2(x, y), 0);
  result = sum;
}`;

let running = false;

const tell = (state) => postMessage(state);

function program(gl, fragment) {
  const result = gl.createProgram();
  for (const [kind, source] of [[gl.VERTEX_SHADER, VERTEX], [gl.FRAGMENT_SHADER, fragment]]) {
    const shader = gl.createShader(kind);
    gl.shaderSource(shader, source);
    gl.compileShader(shader);
    gl.attachShader(result, shader);
  }
  gl.linkProgram(result);
  if (!gl.getProgramParameter(result, gl.LINK_STATUS) && !gl.isContextLost()) throw new Error("the driver rejected the test program");
  return result;
}

function picture(gl, size) {
  const texture = gl.createTexture();
  gl.bindTexture(gl.TEXTURE_2D, texture);
  gl.texStorage2D(gl.TEXTURE_2D, 1, gl.RGBA32UI, size, size);
  for (const side of [gl.TEXTURE_MIN_FILTER, gl.TEXTURE_MAG_FILTER]) gl.texParameteri(gl.TEXTURE_2D, side, gl.NEAREST);
  const target = gl.createFramebuffer();
  gl.bindFramebuffer(gl.FRAMEBUFFER, target);
  gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, texture, 0);
  return { texture, target, size };
}

/** Waits for the card without spinning in circles, because then the CPU would be loaded too. */
async function finished(gl) {
  const fence = gl.fenceSync(gl.SYNC_GPU_COMMANDS_COMPLETE, 0);
  gl.flush();
  while (running && !gl.isContextLost()) {
    const state = gl.clientWaitSync(fence, 0, 0);
    if (state !== gl.TIMEOUT_EXPIRED) break;
    await new Promise((resolve) => setTimeout(resolve, 1));
  }
  gl.deleteSync(fence);
}

async function start() {
  const state = { card: "", software: false, frames: 0, wrong: 0, lost: false, problem: "" };
  try {
    const canvas = new OffscreenCanvas(SMALL, SMALL);
    const gl = canvas.getContext("webgl2", { powerPreference: "high-performance", antialias: false });
    if (!gl) throw new Error("the browser gives no access to the graphics card (WebGL 2)");
    const names = gl.getExtension("WEBGL_debug_renderer_info");
    const full = String(gl.getParameter(names ? names.UNMASKED_RENDERER_WEBGL : gl.RENDERER));
    state.software = /swiftshader|llvmpipe|basic render|software/i.test(full);
    // Chrome gives "ANGLE (manufacturer, card and driver, version)", and only the card is of interest.
    state.card = (/^ANGLE \([^,]+, (.+?)(?: \(0x| Direct3D|, | \(|$)/.exec(full)?.[1] ?? full).slice(0, 80);
    const [work, fold] = [program(gl, WORK), program(gl, FOLD)];
    const [seed, frame, small] = [picture(gl, SIZE), picture(gl, SIZE), picture(gl, SMALL)];
    if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) throw new Error("the graphics card doesn't support the required format");
    const pass = (code, from, to, rounds) => {
      gl.useProgram(code);
      gl.bindTexture(gl.TEXTURE_2D, from.texture);
      gl.bindFramebuffer(gl.FRAMEBUFFER, to.target);
      gl.viewport(0, 0, to.size, to.size);
      if (rounds) gl.uniform1i(gl.getUniformLocation(code, "rounds"), rounds);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
    };
    const answer = new Uint32Array(SMALL * SMALL * 4);
    const compute = async (rounds) => {
      pass(work, seed, frame, rounds);
      await finished(gl);
      pass(fold, frame, small, 0);
      gl.readPixels(0, 0, SMALL, SMALL, gl.RGBA_INTEGER, gl.UNSIGNED_INT, answer);
    };

    // First it fits the amount of work to the card, starting from a small one.
    let rounds = state.software ? 1 : 4;
    for (let i = 0; i < 12 && running && !state.software; i++) {
      const begun = performance.now();
      await compute(rounds);
      const took = performance.now() - begun;
      if (took > TARGET_MS) break;
      rounds = Math.min(4000, Math.ceil(rounds * Math.min(2, TARGET_MS / Math.max(1, took))));
    }
    await compute(rounds);
    const right = answer.slice();
    let told = 0;
    while (running) {
      await compute(rounds);
      if (gl.isContextLost()) {
        state.lost = true;
        tell(state);
        break;
      }
      state.frames++;
      if (answer.some((value, i) => value !== right[i])) state.wrong++;
      if (performance.now() - told > TELL_MS) {
        told = performance.now();
        tell(state);
        await new Promise((resolve) => setTimeout(resolve, 0)); // room for the "stop" command
        if (state.software) break;
      }
    }
    gl.getExtension("WEBGL_lose_context")?.loseContext();
  } catch (error) {
    state.problem = error.message;
    tell(state);
  }
  running = false;
}

onmessage = ({ data }) => {
  if (data === "start" && !running) {
    running = true;
    start();
  } else if (data === "stop") running = false;
};
