#version 460 core
// The substance: flat liquid metal drawn from exact shapes, so the edge is
// one screen pixel wide at any size. Three bodies melt into each other:
//   power  - the power sign, while the VPN is off
//   chaos  - the substance of our emoji pack, while connecting or loading:
//            nine metaballs on their own slow paths, merging and splitting
//   lit    - once on: a solid disc with the same power sign cut out of it,
//            like a pressed, lit button; it only breathes, very calmly
// Dart decides where every drop is; this file only melts them together.
#include <flutter/runtime_effect.glsl>

uniform vec2 uSize;   // logical pixels
uniform vec4 uInk;    // straight colour, alpha last
uniform float uPx;    // one device pixel in shape units
uniform vec3 uWeight; // power, chaos, lit
uniform vec4 uMotion; // shift x, shift y, time, heartbeat
uniform vec4 uSeed;   // random phases, new every launch
uniform float uK;     // how far the free drops melt into the body
uniform float uTurn;  // the body's slow sway, in radians
uniform vec3 uD0;
uniform vec3 uD1;
uniform vec3 uD2;
uniform vec3 uD3;
uniform vec3 uD4;
uniform vec3 uD5;
uniform vec3 uD6;
uniform vec3 uD7;
uniform vec3 uC0;     // the chaos drops: x, y, radius
uniform vec3 uC1;
uniform vec3 uC2;
uniform vec3 uC3;
uniform vec3 uC4;
uniform vec3 uC5;
uniform vec3 uC6;
uniform vec3 uC7;
uniform vec3 uC8;

out vec4 fragColor;

float smin(float a, float b, float k) {
  float h = clamp(0.5 + 0.5 * (b - a) / k, 0.0, 1.0);
  return mix(b, a, h) - k * h * (1.0 - h);
}

float segment(vec2 p, vec2 a, vec2 b) {
  vec2 pa = p - a;
  vec2 ba = b - a;
  return length(pa - ba * clamp(dot(pa, ba) / dot(ba, ba), 0.0, 1.0));
}

// The power sign: a ring open at the top and a bar through the opening.
float power(vec2 p) {
  float ra = 0.25;
  float th = 0.062;
  vec2 sc = vec2(sin(0.75), cos(0.75)); // open 43 degrees either side of up
  vec2 q = vec2(abs(p.x), p.y);
  float ring = ((sc.y * q.x > sc.x * q.y) ? abs(length(q) - ra) : length(q - sc * ra)) - th;
  float bar = segment(p, vec2(0.0, 0.03), vec2(0.0, 0.3)) - th;
  return min(ring, bar);
}

// On: a solid disc, the power sign cut out of it at a smaller size.
float lit(vec2 p) {
  float disc = length(p) - 0.34;
  float k = 0.62;
  return max(disc, -power(p / k) * k);
}

// One metaball's share of the field, as in webapp/loader.js.
float share(vec2 p, vec3 c) {
  vec2 d = p - c.xy;
  float s = c.z * c.z / (dot(d, d) + 1e-6);
  return min(s * s, 4.0);
}

float drop(vec2 p, vec3 d) {
  return d.z <= 0.0005 ? 1e3 : length(p - d.xy) - d.z;
}

void main() {
  vec2 frag = FlutterFragCoord().xy;
  float side = min(uSize.x, uSize.y);
  vec2 p = (frag - uSize * 0.5) / side;
  p.y = -p.y;
  float t = uMotion.z;

  // No ripple on the edges: the signs stay crisp. The body may sway.
  vec2 w = p;
  vec2 s = w - uMotion.xy;
  float c = cos(uTurn);
  float n0 = sin(uTurn);
  s = vec2(c * s.x + n0 * s.y, -n0 * s.x + c * s.y);

  // Changing shape takes the shortest way: every point of the outline
  // travels straight from the old shape to the new one (the distances are
  // blended), so a shape flows into the next without vanishing first.
  float total = 0.0;
  float field = 0.0;
  if (uWeight.x > 0.001) {
    field += uWeight.x * power(s);
    total += uWeight.x;
  }
  if (uWeight.z > 0.001) {
    float b = 1.0 + uMotion.w;
    field += uWeight.z * lit(s / b) * b;
    total += uWeight.z;
  }
  if (uWeight.y > 0.001) {
    float f = share(w, uC0) + share(w, uC1) + share(w, uC2) + share(w, uC3) + share(w, uC4)
            + share(w, uC5) + share(w, uC6) + share(w, uC7) + share(w, uC8);
    // The field turned into a distance: exact for one drop, close where
    // they merge, so the edge stays smooth and shapes can blend with it.
    field += uWeight.y * 0.1 * (pow(max(f, 1e-6), -0.25) - 1.0);
    total += uWeight.y;
  }
  field = total > 0.0 ? field / total : 1e3;

  float k = uK;
  field = smin(field, drop(w, uD0), k);
  field = smin(field, drop(w, uD1), k);
  field = smin(field, drop(w, uD2), k);
  field = smin(field, drop(w, uD3), k);
  field = smin(field, drop(w, uD4), k);
  field = smin(field, drop(w, uD5), k);
  field = smin(field, drop(w, uD6), k);
  field = smin(field, drop(w, uD7), 0.12); // the finger's pull stretches further

  // A soft edge about one and a half screen pixels wide, eased, so curves
  // look smooth rather than stepped.
  float alpha = (1.0 - smoothstep(-0.8, 0.8, field / uPx)) * uInk.a;
  fragColor = vec4(uInk.rgb * alpha, alpha);
}
