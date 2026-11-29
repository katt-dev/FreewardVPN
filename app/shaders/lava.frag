#version 460 core
// The living background: a few large, slow blobs a shade lighter than the
// page, melting into each other. One flat colour, so it stays calm.
#include <flutter/runtime_effect.glsl>

uniform vec2 uSize;  // logical pixels
uniform vec4 uInk;   // straight colour, alpha last
uniform float uPx;   // one device pixel in logical pixels
uniform vec3 uB0;    // x, y, radius, all in logical pixels
uniform vec3 uB1;
uniform vec3 uB2;
uniform vec3 uB3;
uniform vec3 uB4;
uniform vec3 uB5;

out vec4 fragColor;

float smin(float a, float b, float k) {
  float h = clamp(0.5 + 0.5 * (b - a) / k, 0.0, 1.0);
  return mix(b, a, h) - k * h * (1.0 - h);
}

float blob(vec2 p, vec3 b) {
  return length(p - b.xy) - b.z;
}

void main() {
  vec2 p = FlutterFragCoord().xy;
  float k = min(uSize.x, uSize.y) * 0.22;
  float d = blob(p, uB0);
  d = smin(d, blob(p, uB1), k);
  d = smin(d, blob(p, uB2), k);
  d = smin(d, blob(p, uB3), k);
  d = smin(d, blob(p, uB4), k);
  d = smin(d, blob(p, uB5), k);
  // A soft edge about one and a half screen pixels wide, eased, so curves
  // look smooth rather than stepped.
  float alpha = (1.0 - smoothstep(-0.8, 0.8, d / uPx)) * uInk.a;
  fragColor = vec4(uInk.rgb * alpha, alpha);
}
