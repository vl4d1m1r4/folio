const THUMB_WIDTH = 600;

// img = {src, thumb, og, width, height}; src/thumb/og are upload filenames.
// Returns null when there is no src.
export function mediaImage(img, thumbWidthMax = THUMB_WIDTH) {
  if (!img || !img.src) return null;
  const main = "/uploads/" + img.src;
  const width = Number(img.width) || 0;
  const height = Number(img.height) || 0;
  const thumbWidth = width ? Math.min(thumbWidthMax, width) : 0;
  const thumbHeight = width ? Math.max(1, Math.round((height * thumbWidth) / width)) : 0;
  return {
    src: main,
    width,
    height,
    thumb: img.thumb ? "/uploads/" + img.thumb : main,
    thumbWidth: img.thumb ? thumbWidth : width,
    thumbHeight: img.thumb ? thumbHeight : height,
    srcset: img.thumb && width ? `/uploads/${img.thumb} ${thumbWidth}w, ${main} ${width}w` : "",
    og: img.og ? "/uploads/" + img.og : "",
  };
}
