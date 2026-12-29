/* The swarm on the home page. A few hundred lines fly along one bent path, turn about it
   and pass through a frame: the limit. Everything is computed in the vertex shader from
   one number, the flow time. Without WebGL 2 the drawing in the page stays. */
(() => {
const host = document.getElementById("swarm"), body = document.body;
const still = matchMedia("(prefers-reduced-motion:reduce)").matches;
const phone = matchMedia("(max-width:860px)").matches;
const N = phone ? 210 : 420, SEG = 40, END = 11; // END: the flow time at which the composition comes to rest

const vert = `precision highp float;
uniform mat4 projectionMatrix,modelViewMatrix;
attribute float k,side; attribute vec4 seed; attribute vec2 kind;
uniform float uT,uAspect,uH,uPx,uLight; uniform vec2 uBend;
varying float vA,vS,vY,vW;
const float TAU=6.2831853;
vec3 axis(float u){                              // the path: in from far on the right, through the frame, out behind the panel
  return vec3(.42-2.35*u+.16*u*u, .10-.86*u-.17*sin(u*3.1416)-.06*u*u, 1.25*u);
}
vec3 fly(float u,vec4 s,float t){
  vec3 c=axis(u),d=normalize(axis(u+.01)-c);
  vec3 b=normalize(cross(d,vec3(0.,1.,0.))),n=cross(b,d);
  float open=.40+(u<0.?1.05:.62)*pow(abs(u),1.4);
  float a=s.x*TAU+(u<0.?1.9*u:1.9*u/(1.+1.6*u))+.05*t;
  float r=sqrt(s.y)*open;
  vec3 p=c+(cos(a)*b*.82+sin(a)*n*1.12)*r;
  float w=smoothstep(.0,.55,abs(u));
  p+=w*.085*vec3(sin(p.y*2.1+p.z*.9+t*.21),sin(p.z*1.4+p.x*1.7-t*.17),sin(p.x*1.9+p.y*1.2+t*.13));
  p.xy+=uBend*(.10+.22*u*u);
  return p;
}
vec4 cam(vec3 p){return projectionMatrix*modelViewMatrix*vec4(p,1.);}
void main(){
  vec3 p,q; float alpha=1.;
  if(kind.x>1.5){                                // the frame, four edges
    float e=seed.x; vec2 A=e<.5?vec2(-1.,-1.):e<1.5?vec2(1.,-1.):e<2.5?vec2(1.,1.):vec2(-1.,1.);
    vec2 B=e<.5?vec2(1.,-1.):e<1.5?vec2(1.,1.):e<2.5?vec2(-1.,1.):vec2(-1.,-1.);
    vec3 c=axis(0.),b=normalize(vec3(.74,0.,.67)),n=vec3(0.,1.,0.);
    vec2 m=mix(A,B,k),m2=mix(A,B,k+.01);
    p=c+b*m.x*.50+n*m.y*.66; q=c+b*m2.x*.50+n*m2.y*.66; alpha=.95;
  }else{
    float len=.55+.65*seed.z, head;
    if(kind.x>.5){head=-1.05+min(1.,max(0.,(uT-kind.y)/(11.-kind.y)))*(1.25+.55*seed.w);len=.95;alpha=smoothstep(kind.y,kind.y+.6,uT);}
    else head=mod(seed.w*3.4+uT*(.10+.05*seed.z),3.4)-1.3;
    float u=head-len*(1.-k);
    p=fly(u,seed,uT); q=fly(u+.012,seed,uT);
    alpha*=smoothstep(0.,.35,k)*smoothstep(1.,.97,k);
    alpha*=smoothstep(-1.35,-.75,u)*smoothstep(1.3,.8,u);
  }
  vec4 P=cam(p),Q=cam(q);
  vec2 a=P.xy/P.w,b=Q.xy/Q.w,dir=(b-a)*vec2(uAspect,1.); dir/=max(length(dir),1e-6);
  vec2 nrm=vec2(-dir.y,dir.x)/vec2(uAspect,1.);
  float depth=clamp((9.1-P.w)/3.0,0.,1.);
  float w=kind.x>1.5?1.:kind.x>.5?mix(1.4,2.7,uLight):mix(.75,1.2,depth);
  if(kind.x<.5)alpha*=mix(.07,mix(.9,.74,uLight),depth*depth);
  vW=w; vA=alpha; vY=kind.x; vS=side*(w*.5+1.);
  P.xy+=nrm*vS*2./uH*P.w;
  gl_Position=P;
}`;
const frag = `precision highp float;
uniform vec3 uInk,uSwarm; uniform float uLight,uPx;
varying float vA,vS,vY,vW;
void main(){
  float d=abs(vS),c=clamp((vW*.5-d)*uPx+.5,0.,1.);
  vec3 col=uInk;
  if(vY>.5&&vY<1.5){col=uSwarm;if(uLight>.5)col=mix(uSwarm,vec3(.42,.35,.05),clamp((d-(vW*.5-.55))*uPx+.5,0.,1.));}
  gl_FragColor=vec4(col,c*vA);
}`;

const canvas = document.createElement("canvas");
const gl = canvas.getContext("webgl2", {alpha: true, antialias: false, powerPreference: "low-power"});
const flat = () => { host.classList.add("flat"); canvas.remove() };
if (!gl) return flat();

function shader(type, source) {
  const s = gl.createShader(type);
  gl.shaderSource(s, source);
  gl.compileShader(s);
  return s;
}
const program = gl.createProgram();
gl.attachShader(program, shader(gl.VERTEX_SHADER, vert));
gl.attachShader(program, shader(gl.FRAGMENT_SHADER, frag));
gl.linkProgram(program);
if (!gl.getProgramParameter(program, gl.LINK_STATUS)) return flat();
gl.useProgram(program);

/* divisor 0: one value for each corner. divisor 1: one value for each line. */
function attribute(name, size, values, divisor) {
  const at = gl.getAttribLocation(program, name);
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array(values), gl.STATIC_DRAW);
  gl.enableVertexAttribArray(at);
  gl.vertexAttribPointer(at, size, gl.FLOAT, false, 0, 0);
  gl.vertexAttribDivisor(at, divisor);
}

/* a strip of SEG pieces, drawn once for each line */
const k = [], side = [], seed = [], kind = [];
for (let i = 0; i <= SEG; i++) { k.push(i / SEG, i / SEG); side.push(-1, 1) }
let z = 7;
const rnd = () => ((z = (z * 16807) % 2147483647) - 1) / 2147483646;
for (let i = 0; i < N; i++) { seed.push((i * .61803399) % 1, (i + .5) / N, rnd(), rnd()); kind.push(0, 0) }
for (let e = 0; e < 4; e++) { seed.push(e, 0, 0, 0); kind.push(2, 0) }
for (let i = 0; i < 10; i++) { seed.push((i * .381966 + .07) % 1, .12 + .075 * i, .9, 1 - i / 14); kind.push(1, END / 9 * (.6 + (i >> 1))) } // two at a time, one second apart
attribute("k", 1, k, 0);
attribute("side", 1, side, 0);
attribute("seed", 4, seed, 1);
attribute("kind", 2, kind, 1);

gl.disable(gl.DEPTH_TEST);
gl.enable(gl.BLEND);
gl.blendFuncSeparate(gl.SRC_ALPHA, gl.ONE_MINUS_SRC_ALPHA, gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
const at = {};
for (const name of ["projectionMatrix", "modelViewMatrix", "uT", "uAspect", "uH", "uPx", "uLight", "uBend", "uInk", "uSwarm"]) at[name] = gl.getUniformLocation(program, name);
gl.uniform3f(at.uSwarm, 1, 214 / 255, 10 / 255);

function dress() {
  const light = body.dataset.mdColorScheme === "default";
  gl.uniform1f(at.uLight, light ? 1 : 0);
  light ? gl.uniform3f(at.uInk, .09, .09, .1) : gl.uniform3f(at.uInk, .93, .94, .96);
}
function size() {
  const w = host.clientWidth, h = host.clientHeight, px = Math.min(devicePixelRatio, 2);
  canvas.width = Math.floor(w * px);
  canvas.height = Math.floor(h * px);
  gl.viewport(0, 0, canvas.width, canvas.height);
  const f = 1 / Math.tan((phone ? 24 : 30) * Math.PI / 360), near = .1, far = 40;
  gl.uniformMatrix4fv(at.projectionMatrix, false, [f * h / w, 0, 0, 0, 0, f, 0, 0, 0, 0, (near + far) / (near - far), -1, 0, 0, 2 * near * far / (near - far), 0]);
  gl.uniform1f(at.uAspect, w / h);
  gl.uniform1f(at.uH, h);
  gl.uniform1f(at.uPx, px);
}
let time = END, bx = 0, by = 0, tx = 0, ty = 0, tilt = 0;
function draw() {
  /* the camera looks at the middle of the frame from the distance R, a and e are its angles */
  const a = .02 + bx * .07, e = .06 - by * .05 + tilt * .10, R = 7.4;
  const sa = Math.sin(a), ca = Math.cos(a), se = Math.sin(e), ce = Math.cos(e);
  gl.uniformMatrix4fv(at.modelViewMatrix, false, [ca, -sa * se, sa * ce, 0, 0, ce, se, 0, -sa, -ca * se, ca * ce, 0, 0, 0, -R, 1]);
  gl.uniform2f(at.uBend, bx * .35, -by * .25);
  gl.uniform1f(at.uT, time);
  gl.clear(gl.COLOR_BUFFER_BIT);
  gl.drawArraysInstanced(gl.TRIANGLE_STRIP, 0, k.length, N + 14);
}
dress(); size(); draw();
host.append(canvas);
canvas.addEventListener("webglcontextlost", flat);
if (!still) canvas.animate([{opacity: 0}, {opacity: 1}], {duration: 1200, easing: "ease-out"});
new ResizeObserver(() => { size(); draw() }).observe(host);
new MutationObserver(() => { dress(); draw() }).observe(body, {attributes: true, attributeFilter: ["data-md-color-scheme"]});
if (still) return;

/* one clock: a slow start, a steady flight, a long settling. The pointer wakes it again. */
let v = 0, wake = 0, seen = true, last = 0, raf = 0, run = 0, down = 0;
time = 0;
const smooth = x => { x = Math.min(1, Math.max(0, x)); return x * x * (3 - 2 * x) };
function frame(now) {
  raf = 0;
  const dt = Math.min(.05, (now - (last || now)) / 1000);
  last = now;
  run += dt;
  const goal = run < 12 ? smooth(run / 2) * (1 - smooth((run - 8) / 4)) * END / 9 : 0;
  wake = Math.max(0, wake - dt / 3);
  v = Math.max(goal, .5 * smooth(wake));
  time += v * dt;
  const f = 1 - Math.exp(-dt * 2.2);
  bx += (tx - bx) * f;
  by += (ty - by) * f;
  tilt += (down - tilt) * f;
  draw();
  if (run < 12.1 || wake > 0 || Math.abs(tx - bx) + Math.abs(ty - by) + Math.abs(down - tilt) > .002) go(); else last = 0;
}
function go() { if (!raf && seen && !document.hidden) raf = requestAnimationFrame(frame) }
new IntersectionObserver(e => { seen = e[0].isIntersecting; last = 0; go() }).observe(host);
document.addEventListener("visibilitychange", () => { last = 0; go() });
addEventListener("scroll", () => { down = Math.min(1, scrollY / 600); go() }, {passive: true});
addEventListener("pointermove", e => {
  if (e.pointerType === "touch") return;
  tx = e.clientX / innerWidth * 2 - 1;
  ty = e.clientY / innerHeight * 2 - 1;
  if (run >= 12) wake = 1;
  go();
}, {passive: true});
})();
