# Assets

| File | Holds |
| --- | --- |
| `rex-tracks.icon` | The Icon Composer document: `mark.svg` as a matte Liquid Glass layer over `field.svg`, and `mark-dark.svg`, the mark filled with the field's gradient, shown only in Dark. `field.svg` and the glass settings in `icon.json` are copied from rex-fingers, so the two icons match. The mark covers 22% of the canvas, the rex-fingers claw 21%. |
| `logo-tracks-glass-rex.png`, `logo-tracks-glass-rex-dark.png` | Its renders at 512 px, the README logo. Regenerate from `assets/` with `ictool` (in Xcode's Icon Composer app), then rewrite the light one as 8-bit, because ictool writes it at 16 bits per channel (1.2 MB instead of 0.2 MB). |
| `logo-tracks-black.svg`, `logo-tracks-white.svg` | The bare mark. |

Regenerate the renders:

```sh
ICTOOL="/Applications/Xcode.app/Contents/Applications/Icon Composer.app/Contents/Executables/ictool"
"$ICTOOL" rex-tracks.icon --export-image --output-file logo-tracks-glass-rex.png \
  --platform macOS --rendition Default --width 256 --height 256 --scale 2
"$ICTOOL" rex-tracks.icon --export-image --output-file logo-tracks-glass-rex-dark.png \
  --platform macOS --rendition Dark --width 256 --height 256 --scale 2
```
