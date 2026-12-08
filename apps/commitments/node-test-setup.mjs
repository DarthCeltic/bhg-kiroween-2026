// Loaded with --import before every Commitments test file (see package.json "test").
//
// 1. The synthetic calendar and planning fixtures are written for America/New_York. Pin the
//    process time zone so local-time rendering does not depend on the machine (CI runners use UTC).
// 2. The mounted-component harnesses settle React state with a fixed number of event-loop turns.
//    Node runs WebCrypto digests on the libuv thread pool, so on a busy machine a SHA-256 can
//    finish after those turns and the test reads a half-updated screen. Compute SHA digests with
//    node:crypto instead: the bytes are identical, the promise still resolves asynchronously, and
//    completion no longer depends on thread-pool scheduling.
import { createHash } from "node:crypto";

process.env.TZ = "America/New_York";

const hashNames = new Map([
  ["SHA-1", "sha1"],
  ["SHA-256", "sha256"],
  ["SHA-384", "sha384"],
  ["SHA-512", "sha512"],
]);

const subtlePrototype = Object.getPrototypeOf(globalThis.crypto.subtle);
const threadPoolDigest = subtlePrototype.digest;

function bytesOf(data) {
  if (data instanceof ArrayBuffer) return new Uint8Array(data);
  if (ArrayBuffer.isView(data)) return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  return null;
}

Object.defineProperty(subtlePrototype, "digest", {
  configurable: true,
  writable: true,
  value: function digest(algorithm, data) {
    const name = typeof algorithm === "string" ? algorithm : algorithm?.name;
    const hashName = typeof name === "string" ? hashNames.get(name.toUpperCase()) : undefined;
    const bytes = bytesOf(data);
    if (!hashName || !bytes) return threadPoolDigest.call(this, algorithm, data);
    const result = createHash(hashName).update(bytes).digest();
    return Promise.resolve(result.buffer.slice(result.byteOffset, result.byteOffset + result.byteLength));
  },
});
