# Vendored browser libraries

These files are copied unmodified from the published npm packages. To
update one, fetch the new package with `npm pack <name>@<version>
--ignore-scripts`, check its sha256 below against the registry, and copy
the same files again.

| Files | Package | Version | Licence | sha256 of the npm tarball |
|---|---|---|---|---|
| `recordrtc-5.6.2.min.js` | `recordrtc` | 5.6.2 | MIT (`recordrtc-LICENSE.txt`) | `0cd49fa16158595943a92084b91cf0e8443524e3dfae6bf377048f105e00eb14` |
| `mediapipe/face_detection/` (models only) | `@mediapipe/face_detection` | 0.4.1646425229 | Apache-2.0 | `0860724d3ad0de680dd5da59c0b1333f2330aa4ea969157d0aea5d7c0d6e2a95` |
| `mediapipe/face_mesh/` (models only) | `@mediapipe/face_mesh` | 0.4.1633559619 | Apache-2.0 | `a65c9a7509560f29e574c026dc6a667d2154617eb3ba0c287db02350de0c116f` |

## Loaded from jsDelivr

Third-party code and fonts that are large and identical for everyone come
from `cdn.jsdelivr.net` at exact versions, never a range or `latest`
(`TestExternalResourcesArePinned` fails otherwise). Script tags carry
Subresource Integrity, so a changed file is refused rather than run.

| What | URL base | Version | Licence | Integrity |
|---|---|---|---|---|
| MediaPipe camera utils, face detection, face mesh: loader scripts | `npm/@mediapipe/camera_utils@0.3.1675466862`, `npm/@mediapipe/face_detection@0.4.1646425229`, `npm/@mediapipe/face_mesh@0.4.1633559619` | as listed | Apache-2.0 | `integrity` on the three tags in `templates/pages/exam.html` |
| MediaPipe WebAssembly (`*_wasm_bin.js`, `*_wasm_bin.wasm`, SIMD and plain) | the same two solution packages | as listed | Apache-2.0 | none: MediaPipe's loader fetches them itself, so they are pinned by version only |
| Inter variable font, latin and latin-ext (console pages) | `npm/@fontsource-variable/inter@5.3.2` | 5.3.2 | OFL-1.1 | none (fonts in CSS cannot carry it) |
| Inter static and variable fonts (website pages, `frappe-website.css`) | `gh/rsms/inter@v4.0/docs/font-files` | v4.0 | OFL-1.1 | none |

Notes:

- The MediaPipe models (`.binarypb`, `.tflite`, the face mesh's packed
  assets and their loader) are served by Invigil with the release's asset
  version. `static/js/gazer.js` sends `locateFile` for code to jsDelivr and
  for models to `/static/vendor/mediapipe/`; its CDN bases must match the
  versions in `exam.html`.
- `face_detection/` holds only the short-range model, which is the one
  `gazer.js` asks for (`faceDetectionModel: "short"`). Using the full-range
  model means copying `face_detection_full.binarypb` and
  `face_detection_full_range*.tflite` from the package as well.
- MediaPipe picks the SIMD or plain WebAssembly build at run time; both are
  on the CDN. It needs WebGL: without it `gazer.js` does not start face
  tracking, and it stops tracking after a few failed frames in a row.
- Every file moved to the CDN was checked byte for byte (sha256) against the
  copy that was vendored before. Inter `v4.1` differs from `v4.0`; keep the
  version the CSS was written for, or check the new files.
- Exam devices, exam-hall networks and Safe Exam Browser URL filters must
  allow `cdn.jsdelivr.net`.

## Studio and admin pages

| Files | Source | Version | Licence | Check |
|---|---|---|---|---|
| `oat-1.1.0.min.css`, `oat-1.1.0.min.js` | Oat UI (`knadh/oat`) | 1.1.0 | MIT | copied from the design demo the theme was made with; compare with the upstream 1.1.0 release when updating |
| `tabler-icons-3.59.0.svg` | Tabler Icons (`tabler/tabler-icons`), outline set | 3.59.0 | MIT | 83 icons copied from `icons/outline/` of the package `@tabler/icons` 3.59.0 (npm tarball sha256 `040d31c8f0ac051ac70973ce76e2c643b73aba5a19d94949ae8182a662c23164`) into one sprite of `<symbol>`s (paths unchanged); used by the `icon` template in `templates/console.html` |

- Oat styles plain HTML elements, so it cannot share a page with Bootstrap.
  Only the pages on the `console` layout (`templates/console.html`) load it,
  with `static/css/invigil-oat-theme.css` and `static/css/console.css` on top.
- Inter comes from jsDelivr (see above), latin and latin-ext only.
