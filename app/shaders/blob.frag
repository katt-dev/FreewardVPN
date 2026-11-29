#version 460 core
// The tab bar's selector: a liquid pill with a small drop that trails it,
// melted together, in one flat colour.
#include <flutter/runtime_effect.glsl>

uniform vec2 uSize;  // logical pixels
uniform vec4 uInk;   // straight colour, alpha last
uniform float uPx;   // one device pixel in logical pixels
uniform vec4 uPill;  // centre x, centre y, half width, half height
uniform vec3 uDrop;  // x, y, radius
uniform float uMelt; // how far the drop melts into the pill

out vec4 fragColor;

float smin(float a, float b, float k) {
  float h = clamp(0.5 + 0.5 * (b - a) / k, 0.0, 1.0);
  return mix(b, a, h) - k * h * (1.0 - h);
}

float pill(vec2 p, vec2 hb) {
  float r = min(hb.x, hb.y);
  vec2 q = abs(p) - hb + r;
  return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}

void main() {
  vec2 p = FlutterFragCoord().xy;
  float d = pill(p - uPill.xy, uPill.zw);
  if (uDrop.z > 0.1) d = smin(d, length(p - uDrop.xy) - uDrop.z, uMelt);
  // A soft edge about one and a half screen pixels wide, eased, so curves
  // look smooth rather than stepped.
  float alpha = (1.0 - smoothstep(-0.8, 0.8, d / uPx)) * uInk.a;
  fragColor = vec4(uInk.rgb * alpha, alpha);
}
