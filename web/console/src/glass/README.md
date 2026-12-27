# Liquid Glass UI

From https://github.com/bilalgursen/liquid-glass (commit `eb79ea775ff7f099145a2731c4468dc756337fbf`, v3.4, MIT, see `LICENSE`).
Only what `GlassLayer` and `GlassLens` need is here. The phone's bottom navigation uses them, see `src/components/v5/DockGlassBody.tsx`.

`engine.ts`, `dom-snapshot.ts` and `glass-layer.tsx` are unmodified. `glass-lens.tsx` has one change, marked `HomeLab patch`:
when the highlight's colour is translucent, the lens shows the container's own glass beneath it instead of a solid fill, and has no inner shading. Its colours are read again on every press.

To update, copy the same four files from a newer commit, put the marked change back and change the commit above.
