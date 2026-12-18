/** A silent WAV with no samples. */
const silence =
  "data:audio/wav;base64,UklGRiQAAABXQVZFZm10IBAAAAABAAEAQB8AAIA+AAACABAAZGF0YQAAAAA=";

/**
 * An audio element started at the tap, before a preview is fetched (#1319).
 * Safari lets a page play sound only right after a tap; a voice that takes
 * seconds to load, such as one made from a recording, would otherwise be
 * blocked by the time it arrives. The same element, unlocked by playing
 * silence at the tap, may then play it.
 */
export function previewPlayer(): HTMLAudioElement {
  const a = new Audio();
  a.src = silence;
  void a.play()?.catch(() => {});
  return a;
}

/** Plays blob in a, from previewPlayer, and calls done when it ends. */
export async function playPreview(
  a: HTMLAudioElement,
  blob: Blob,
  done: () => void,
): Promise<void> {
  const url = URL.createObjectURL(blob);
  a.onended = () => {
    URL.revokeObjectURL(url);
    done();
  };
  a.src = url;
  await a.play();
}
