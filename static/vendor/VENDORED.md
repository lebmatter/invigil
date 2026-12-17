# Vendored browser libraries

These files are copied unmodified from the published npm packages, so the
exam page loads nothing from a CDN. To update one, fetch the new package
with `npm pack <name>@<version> --ignore-scripts`, check its sha256 below
against the registry, and copy the same files again.

| Files | Package | Version | Licence | sha256 of the npm tarball |
|---|---|---|---|---|
| `recordrtc-5.6.2.min.js` | `recordrtc` | 5.6.2 | MIT (`recordrtc-LICENSE.txt`) | `0cd49fa16158595943a92084b91cf0e8443524e3dfae6bf377048f105e00eb14` |
| `mediapipe/camera_utils/` | `@mediapipe/camera_utils` | 0.3.1675466862 | Apache-2.0 | `e78977d638fa3fc956272eb2fc5a03d27e5b82457cb46c779bf4c6caa4a3bdaa` |
| `mediapipe/face_detection/` | `@mediapipe/face_detection` | 0.4.1646425229 | Apache-2.0 | `0860724d3ad0de680dd5da59c0b1333f2330aa4ea969157d0aea5d7c0d6e2a95` |
| `mediapipe/face_mesh/` | `@mediapipe/face_mesh` | 0.4.1633559619 | Apache-2.0 | `a65c9a7509560f29e574c026dc6a667d2154617eb3ba0c287db02350de0c116f` |

Notes:

- `face_detection/` holds only the short-range model, which is the one
  `static/js/gazer.js` asks for (`faceDetectionModel: "short"`). Using the
  full-range model means copying `face_detection_full.binarypb` and
  `face_detection_full_range*.tflite` from the package as well.
- Both the SIMD and the plain WebAssembly builds are kept; MediaPipe picks
  one at run time depending on the browser.
- `gazer.js` points MediaPipe's `locateFile` at `/static/vendor/mediapipe/`.

## Studio and admin pages

| Files | Source | Version | Licence | Check |
|---|---|---|---|---|
| `oat-1.1.0.min.css`, `oat-1.1.0.min.js` | Oat UI (`knadh/oat`) | 1.1.0 | MIT | copied from the design demo the theme was made with; compare with the upstream 1.1.0 release when updating |
| `inter/` | `@fontsource-variable/inter` | 5.3.2 | OFL-1.1 (`inter/LICENSE`) | npm tarball sha256 `3f4591ec7f7cf1763ce7afb6dc8c4c351ae7c942f18ec344491acb231b27a409` |
| `tabler-icons-3.59.0.svg` | Tabler Icons (`tabler/tabler-icons`), outline set | 3.59.0 | MIT | 17 icons copied from `icons/outline/` at tag `v3.59.0` into one sprite of `<symbol>`s (paths unchanged); used by the `icon` template in `templates/console.html` |

- Oat styles plain HTML elements, so it cannot share a page with Bootstrap.
  Only the pages on the `console` layout (`templates/console.html`) load it,
  with `static/css/invigil-oat-theme.css` and `static/css/console.css` on top.
- `inter/` holds the latin and latin-ext variable fonts only.
