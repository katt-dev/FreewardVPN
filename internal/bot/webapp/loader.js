// The living substance from our emoji pack: one flat colour, slowly flowing,
// splitting and merging around the logo. Every drop follows its own random
// path, so it never repeats. The loading screen and the home screen share it.
(() => {
  const between = (low, high) => low + Math.random() * (high - low);

  // Two slow waves per axis at unrelated speeds never quite line up again.
  function drop(radius, reach) {
    const wave = () => ({
      size: between(0.5, 1) * reach,
      speed: between(0.12, 0.42) * (Math.random() < 0.5 ? -1 : 1),
      phase: between(0, Math.PI * 2),
    });
    return { radius, breathe: between(0.3, 0.7), phase: between(0, 6), x: [wave(), wave()], y: [wave(), wave()] };
  }

  const follow = (waves, time) =>
    waves.reduce((sum, w) => sum + Math.sin(time * w.speed + w.phase) * w.size * 0.62, 0);

  const fragment = `
    #extension GL_OES_standard_derivatives : enable
    #ifdef GL_FRAGMENT_PRECISION_HIGH
    precision highp float;
    #else
    precision mediump float;
    #endif
    varying vec2 spot;
    uniform vec3 drops[9];
    uniform vec3 ink;
    void main() {
      float field = 0.0;
      for (int i = 0; i < 9; i++) {
        vec2 d = spot - drops[i].xy;
        float share = drops[i].z / (dot(d, d) + 1e-6);
        field += min(share * share, 4.0); // the centre of a drop would overflow
      }
      // The edge is exactly one screen pixel wide, so it is smooth at any size.
      float alpha = clamp((field - 1.0) / max(fwidth(field), 1e-4) + 0.5, 0.0, 1.0);
      gl_FragColor = vec4(ink * alpha, alpha);
    }`;

  // smoothPainter draws on the graphics chip at the screen's own resolution.
  // It returns nothing where that is not available.
  function smoothPainter(canvas, ink, size) {
    const gl = canvas.getContext("webgl", { premultipliedAlpha: true, antialias: false });
    if (!gl || !gl.getExtension("OES_standard_derivatives")) return null;
    const shown = canvas.clientWidth || size;
    canvas.width = canvas.height = Math.min(1024, Math.round(shown * Math.min(window.devicePixelRatio || 1, 3)));
    const shader = (kind, source) => {
      const made = gl.createShader(kind);
      gl.shaderSource(made, source);
      gl.compileShader(made);
      return gl.getShaderParameter(made, gl.COMPILE_STATUS) ? made : null;
    };
    const vertex = shader(gl.VERTEX_SHADER, `
      attribute vec2 corner;
      varying vec2 spot;
      void main() { spot = vec2(corner.x, -corner.y) * 0.5; gl_Position = vec4(corner, 0.0, 1.0); }`);
    const pixel = shader(gl.FRAGMENT_SHADER, fragment);
    if (!vertex || !pixel) return null;
    const program = gl.createProgram();
    gl.attachShader(program, vertex);
    gl.attachShader(program, pixel);
    gl.linkProgram(program);
    if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return null;
    gl.useProgram(program);
    gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]), gl.STATIC_DRAW);
    const corner = gl.getAttribLocation(program, "corner");
    gl.enableVertexAttribArray(corner);
    gl.vertexAttribPointer(corner, 2, gl.FLOAT, false, 0, 0);
    gl.uniform3f(gl.getUniformLocation(program, "ink"), ink[0] / 255, ink[1] / 255, ink[2] / 255);
    gl.viewport(0, 0, canvas.width, canvas.height);
    const where = gl.getUniformLocation(program, "drops");
    const packed = new Float32Array(27); // unused drops stay at zero size
    return (placed) => {
      placed.forEach((p, i) => packed.set([p.x, p.y, p.squared], i * 3));
      gl.uniform3fv(where, packed);
      gl.drawArrays(gl.TRIANGLE_STRIP, 0, 4);
    };
  }

  // pixelPainter works everywhere, one pixel at a time on the processor.
  function pixelPainter(canvas, ink, size) {
    const context = canvas.getContext("2d");
    canvas.width = canvas.height = size;
    const image = context.createImageData(size, size);
    for (let i = 0; i < image.data.length; i += 4) image.data.set(ink, i);
    return (placed) => {
      const { data } = image;
      let index = 3;
      for (let row = 0; row < size; row++) {
        const py = (row + 0.5) / size - 0.5;
        for (let column = 0; column < size; column++) {
          const px = (column + 0.5) / size - 0.5;
          let field = 0;
          for (const p of placed) {
            const dx = px - p.x;
            const dy = py - p.y;
            const share = p.squared / (dx * dx + dy * dy + 1e-6);
            field += share * share;
          }
          // A narrow band around the edge gives a perfectly smooth outline.
          const alpha = (field - 0.96) / 0.08;
          data[index] = alpha <= 0 ? 0 : alpha >= 1 ? 255 : alpha * 255;
          index += 4;
        }
      }
      context.putImageData(image, 0, 0);
    };
  }

  window.substance = (canvas, ink, size, { gap = 0, count = 6 } = {}) => {
    const started = performance.now();
    const draw = smoothPainter(canvas, ink, size) ?? pixelPainter(canvas, ink, size);

    // The first drop holds the centre so the logo always sits on solid colour.
    const drops = [
      drop(0.145, 0),
      drop(0.085, 0.2), drop(0.075, 0.23), drop(0.07, 0.26),
      drop(0.06, 0.29), drop(0.055, 0.31), drop(0.045, 0.33),
      drop(0.05, 0.27), drop(0.04, 0.34),
    ].slice(0, count + 1);

    let running = true;
    let resting = false;
    let drawn = 0;
    let kicked = -1e9;

    function paint(now) {
      if (!running) return;
      requestAnimationFrame(paint);
      if (resting || document.hidden || now - drawn < gap) return;
      drawn = now;
      const time = (now - started) / 1000;
      // A kick throws the drops outward and lets them flow back together.
      const since = (now - kicked) / 1300;
      const spread = 1 + (since < 1 ? 0.75 * Math.sin(Math.PI * since) ** 2 : 0);
      draw(drops.map((d) => {
        const radius = d.radius * (1 + 0.14 * Math.sin(time * d.breathe + d.phase));
        return { x: follow(d.x, time) * spread, y: follow(d.y, time) * spread, squared: radius * radius };
      }));
    }

    requestAnimationFrame(paint);
    return {
      stop() { running = false; },
      rest(value) { resting = value; },
      kick() { kicked = performance.now(); },
    };
  };

  // Browser storage can be missing or blocked, and the page must work anyway.
  let unsaved = null;
  window.themeChoice = {
    get() {
      if (unsaved) return unsaved;
      try {
        return localStorage.getItem("freeward-theme") ?? "auto";
      } catch {
        return "auto";
      }
    },
    set(choice) {
      try {
        localStorage.setItem("freeward-theme", choice);
      } catch {
        unsaved = choice; // lasts until the app is closed
      }
    },
    scheme(choice = this.get()) {
      if (choice === "dark" || choice === "light") return choice;
      return window.Telegram?.WebApp?.colorScheme ??
        (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light");
    },
  };

  const screen = document.getElementById("splash");
  const started = performance.now();
  const scheme = window.themeChoice.scheme();
  document.documentElement.dataset.theme = scheme;
  screen.classList.add(scheme);
  const flow = window.substance(screen.querySelector("canvas"),
    scheme === "dark" ? [255, 255, 255] : [14, 14, 16], 480, { count: 6 });

  // The screen stays long enough to be seen rather than flash past.
  window.splash = {
    hide() {
      const wait = Math.max(0, 1400 - (performance.now() - started));
      setTimeout(() => {
        screen.classList.add("done");
        setTimeout(() => {
          flow.stop();
          screen.hidden = true;
        }, 700);
      }, wait);
    },
  };
})();
