// Bundled into the runtime and evaluated before the snapshot. Scripts get
// Buffer as a global, and from "buffer" or "node:buffer".
import { Buffer } from "buffer";
globalThis.Buffer = Buffer;
