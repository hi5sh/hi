// A 3D model in the page: turn it, zoom, and move it, with a mouse or
// fingers. From hi's hi-dev-3d skill; change it freely.
//
//   const close = await showModel(element, "/models/<id>.glb");
//   close(); // when the element goes
//
// The element needs a height of its own. It throws when the file doesn't
// load or the browser has no WebGL: show people a sentence then.

import {
  ACESFilmicToneMapping,
  Box3,
  DirectionalLight,
  EdgesGeometry,
  HemisphereLight,
  LineBasicMaterial,
  LineSegments,
  type Material,
  Mesh,
  PerspectiveCamera,
  Scene,
  Sphere,
  Vector3,
  WebGLRenderer,
} from "three";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
import { GLTFLoader } from "three/examples/jsm/loaders/GLTFLoader.js";

export async function showModel(element: HTMLElement, url: string): Promise<() => void> {
  const model = (await new GLTFLoader().loadAsync(url)).scene;
  const renderer = new WebGLRenderer({ antialias: true, alpha: true });
  renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
  renderer.toneMapping = ACESFilmicToneMapping;
  renderer.domElement.style.display = "block";
  element.append(renderer.domElement);

  const scene = new Scene();
  scene.add(model, new HemisphereLight(0xffffff, 0x8890a0, 1.6));

  // The edges, as CAD programs draw them. A model of very many triangles
  // goes without: they would cost more than they show.
  const lines = new LineBasicMaterial({ color: 0x2b3038 });
  const meshes: Mesh[] = [];
  model.traverse((node) => {
    if (node instanceof Mesh) {
      meshes.push(node);
    }
  });
  const triangles = meshes.reduce((sum, mesh) => sum + (mesh.geometry.index?.count ?? 0) / 3, 0);
  if (triangles < 500_000) {
    for (const mesh of meshes) {
      mesh.add(new LineSegments(new EdgesGeometry(mesh.geometry, 25), lines));
    }
  }

  const ball = new Box3().setFromObject(model).getBoundingSphere(new Sphere());
  const radius = ball.radius || 1;
  const camera = new PerspectiveCamera(35, 1, radius / 100, radius * 100);
  const controls = new OrbitControls(camera, renderer.domElement);
  const lamp = new DirectionalLight(0xffffff, 2.2);
  lamp.position.set(0.4, 0.8, 1);
  camera.add(lamp);
  scene.add(camera);

  const draw = () => renderer.render(scene, camera);
  const fit = () => {
    const width = element.clientWidth || 1;
    const height = element.clientHeight || 1;
    renderer.setSize(width, height);
    camera.aspect = width / height;
    camera.updateProjectionMatrix();
    draw();
  };
  fit();
  // Far enough for the whole model, also in a narrow window.
  const half = (camera.fov * Math.PI) / 360;
  const distance =
    (radius / Math.sin(Math.min(half, Math.atan(Math.tan(half) * camera.aspect)))) * 1.05;
  camera.position.copy(
    new Vector3(0.9, 0.7, 1.1).normalize().multiplyScalar(distance).add(ball.center),
  );
  controls.target.copy(ball.center);
  controls.update();
  draw();

  // Drawn when something changes, not all the time.
  controls.addEventListener("change", draw);
  const resized = new ResizeObserver(fit);
  resized.observe(element);

  return () => {
    resized.disconnect();
    controls.dispose();
    model.traverse((node) => {
      if (node instanceof Mesh || node instanceof LineSegments) {
        node.geometry.dispose();
        for (const material of [node.material].flat() as Material[]) {
          material.dispose();
        }
      }
    });
    renderer.dispose();
    // A browser keeps only a few of these: give it back at once.
    renderer.forceContextLoss();
    renderer.domElement.remove();
  };
}
