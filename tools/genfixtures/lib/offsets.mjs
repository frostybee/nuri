// UTF-16 code unit offsets, which vscode-textmate reports, to UTF-8 byte offsets.

/**
 * Build a mapping from UTF-16 code unit offset → UTF-8 byte offset for a line.
 * @param {string} line
 * @returns {number[]} map where map[utf16Offset] = utf8ByteOffset
 */
export function buildUtf16ToUtf8Map(line) {
  const map = [0];
  let utf8Pos = 0;
  for (let i = 0; i < line.length; ) {
    const cp = line.codePointAt(i);
    const utf16Len = cp > 0xFFFF ? 2 : 1;
    const utf8Len = cp <= 0x7F ? 1 : cp <= 0x7FF ? 2 : cp <= 0xFFFF ? 3 : 4;
    utf8Pos += utf8Len;
    for (let j = 0; j < utf16Len; j++) {
      map.push(utf8Pos);
    }
    i += utf16Len;
  }
  return map;
}

export function utf16ToUtf8(map, utf16Offset) {
  if (utf16Offset >= map.length) return map[map.length - 1];
  return map[utf16Offset];
}
