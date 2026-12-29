const machine = Object.freeze({ amd64: 0x8664, arm64: 0xaa64 });

export function assertPEArchitecture(image, target, label = "PE image") {
  if (!Buffer.isBuffer(image) || !Object.hasOwn(machine, target)) throw new Error(`${label}: unsupported image or architecture`);
  if (image.length < 0x40 || image.readUInt16LE(0) !== 0x5a4d) throw new Error(`${label}: not a PE executable`);
  const pe = image.readUInt32LE(0x3c);
  if (pe < 0x40 || pe + 6 > image.length || image.readUInt32LE(pe) !== 0x00004550) throw new Error(`${label}: invalid PE header`);
  if (image.readUInt16LE(pe + 4) !== machine[target]) throw new Error(`${label}: not a Windows ${target} executable`);
}
