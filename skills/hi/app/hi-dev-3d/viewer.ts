// A 3D model in the page: turn it, zoom, and move it, with a mouse or
// fingers. From hi's hi-dev-3d skill; change it freely.
//
//   const close = await showModel(element, "/models/<id>.glb");
//   close(); // when the element goes
//
// close.look() is where the person looks from now: send it with a message
// to design-chat.ts, whose model then sees what the person sees.
//
// onPick hears a click on the model: which part, and the ray that
// design-chat.ts takes, so that people can say "remove this". A dot shows
// the place. A click beside the model gives null.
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
  MeshBasicMaterial,
  PerspectiveCamera,
  Raycaster,
  Scene,
  Sphere,
  SphereGeometry,
  Vector2,
  Vector3,
  WebGLRenderer,
} from "three";
import { OrbitControls } from "three/examples/jsm/controls/OrbitControls.js";
import { GLTFLoader } from "three/examples/jsm/loaders/GLTFLoader.js";

// Look is where the person looks from, in the file's millimetres, Z up.
export type Look = {
  eye: [number, number, number];
  target: [number, number, number];
  up: [number, number, number];
  fov: number;
};

export type Pick = {
  // The part's name in the file.
  part: string;
  // In the file's millimetres, Z up: a GLB has metres, and Y up.
  ray: { origin: [number, number, number]; direction: [number, number, number] };
};

export async function showModel(
  element: HTMLElement,
  url: string,
  onPick?: (pick: Pick | null) => void,
): Promise<(() => void) & { look: () => Look }> {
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

  const dot = new Mesh(
    new SphereGeometry(radius / 80),
    new MeshBasicMaterial({ color: 0xff5a1f, depthTest: false }),
  );
  dot.renderOrder = 1;
  dot.visible = false;
  scene.add(dot);
  let pressed = { x: 0, y: 0 };
  const press = (event: PointerEvent) => {
    pressed = { x: event.clientX, y: event.clientY };
  };
  const release = (event: PointerEvent) => {
    // A drag turns the model.
    if (
      event.button !== 0 ||
      Math.hypot(event.clientX - pressed.x, event.clientY - pressed.y) > 4
    ) {
      return;
    }
    const box = renderer.domElement.getBoundingClientRect();
    const ray = new Raycaster();
    ray.setFromCamera(
      new Vector2(
        ((event.clientX - box.left) / box.width) * 2 - 1,
        1 - ((event.clientY - box.top) / box.height) * 2,
      ),
      camera,
    );
    const [hit] = ray.intersectObjects(meshes, false);
    dot.visible = hit !== undefined;
    if (hit) {
      dot.position.copy(hit.point);
    }
    draw();
    if (!hit) {
      onPick?.(null);
      return;
    }
    // From just outside the surface: what is in front of it may be hidden
    // in the page, and is still there in the file.
    const way = ray.ray.direction;
    const from = hit.point.clone().addScaledVector(way, -radius / 500);
    onPick?.({
      part: hit.object.name || hit.object.parent?.name || "",
      ray: {
        origin: [from.x * 1000, -from.z * 1000, from.y * 1000],
        direction: [way.x, -way.z, way.y],
      },
    });
  };
  if (onPick) {
    renderer.domElement.addEventListener("pointerdown", press);
    renderer.domElement.addEventListener("pointerup", release);
  }

  // Drawn when something changes, not all the time.
  controls.addEventListener("change", draw);
  const resized = new ResizeObserver(fit);
  resized.observe(element);

  // From the GLB's metres with Y up.
  const inFile = (v: Vector3, scale: number): [number, number, number] => [
    v.x * scale,
    -v.z * scale,
    v.y * scale,
  ];
  const look = (): Look => ({
    eye: inFile(camera.position, 1000),
    target: inFile(controls.target, 1000),
    up: inFile(camera.up, 1),
    fov: (camera.fov * Math.PI) / 180,
  });

  const close = () => {
    resized.disconnect();
    controls.dispose();
    dot.geometry.dispose();
    dot.material.dispose();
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
  return Object.assign(close, { look });
}
