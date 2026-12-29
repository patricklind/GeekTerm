import assert from "node:assert/strict";
import { test } from "node:test";
import { assertPEArchitecture } from "./pe.mjs";

function fixture(machine) {
  const image = Buffer.alloc(128);
  image.writeUInt16LE(0x5a4d, 0);
  image.writeUInt32LE(0x40, 0x3c);
  image.writeUInt32LE(0x00004550, 0x40);
  image.writeUInt16LE(machine, 0x44);
  return image;
}

test("accepts PE images with the requested Windows machine type", () => {
  assert.doesNotThrow(() => assertPEArchitecture(fixture(0x8664), "amd64"));
  assert.doesNotThrow(() => assertPEArchitecture(fixture(0xaa64), "arm64"));
});

test("rejects an architecture mismatch and malformed headers", () => {
  assert.throws(() => assertPEArchitecture(fixture(0x8664), "arm64"), /not a Windows arm64 executable/);
  assert.throws(() => assertPEArchitecture(Buffer.alloc(128), "amd64"), /not a PE executable/);
  const badOffset = fixture(0x8664);
  badOffset.writeUInt32LE(0xfffffff0, 0x3c);
  assert.throws(() => assertPEArchitecture(badOffset, "amd64"), /invalid PE header/);
});
