// Installs the globals handler scripts get beyond the JavaScript language:
// console, TextEncoder, TextDecoder, atob, btoa, crypto, URL and
// URLSearchParams. It also replaces Math.random, whose QuickJS seed would
// be the same in every instance made from the snapshot.
//
// natives holds the Rust functions from natives.rs. It is only reachable
// here.
(function (natives) {
  const {
    log,
    utf8Encode,
    utf8Decode,
    atob,
    btoa,
    randomBytes,
    randomFloat,
    urlParse,
    urlSet,
    formParse,
    formSerialize,
  } = natives;

  // ---- console ----

  function format(value) {
    if (typeof value === "string") return value;
    if (value instanceof Error) return value.stack ? `${value}\n${value.stack}` : String(value);
    if (typeof value === "object" && value !== null) {
      try {
        const json = JSON.stringify(value);
        if (json !== undefined) return json;
      } catch {}
    }
    return String(value);
  }

  function logger(toStderr) {
    return (...args) => log(toStderr, args.map(format).join(" ") + "\n");
  }

  globalThis.console = {
    log: logger(false),
    info: logger(false),
    debug: logger(false),
    warn: logger(true),
    error: logger(true),
  };

  // ---- text ----

  class TextEncoder {
    get encoding() {
      return "utf-8";
    }
    encode(input = "") {
      return utf8Encode(String(input));
    }
  }

  // TextDecoder decodes UTF-8 only. Invalid bytes become U+FFFD.
  class TextDecoder {
    constructor(label = "utf-8") {
      const normalized = String(label).trim().toLowerCase();
      if (normalized !== "utf-8" && normalized !== "utf8" && normalized !== "unicode-1-1-utf-8") {
        throw new RangeError(`TextDecoder: unsupported encoding ${label}`);
      }
    }
    get encoding() {
      return "utf-8";
    }
    decode(input) {
      return utf8Decode(input);
    }
  }

  globalThis.TextEncoder = TextEncoder;
  globalThis.TextDecoder = TextDecoder;
  globalThis.atob = (text) => atob(String(text));
  globalThis.btoa = (text) => btoa(String(text));

  // ---- randomness ----

  Math.random = () => randomFloat();

  const integerArrays = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, BigInt64Array, BigUint64Array];

  globalThis.crypto = {
    getRandomValues(array) {
      if (!integerArrays.some((type) => array instanceof type)) {
        throw new TypeError("crypto.getRandomValues: expected an integer typed array");
      }
      if (array.byteLength > 65536) {
        throw new RangeError("crypto.getRandomValues: at most 65536 bytes");
      }
      new Uint8Array(array.buffer, array.byteOffset, array.byteLength).set(randomBytes(array.byteLength));
      return array;
    },
    randomUUID() {
      const bytes = randomBytes(16);
      bytes[6] = (bytes[6] & 0x0f) | 0x40;
      bytes[8] = (bytes[8] & 0x3f) | 0x80;
      const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
      return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
    },
  };

  // ---- URL and URLSearchParams ----
  //
  // Parsing and the setters are done in Rust by the url crate, which follows
  // the URL standard. A URL's searchParams and its search stay in step.

  const searchParamsLists = new WeakMap(); // URLSearchParams -> [[name, value], ...]
  const searchParamsOwners = new WeakMap(); // URLSearchParams -> URL
  const urlParts = new WeakMap(); // URL -> parts from urlParse
  const urlSearchParams = new WeakMap(); // URL -> URLSearchParams

  function listOf(params) {
    const list = searchParamsLists.get(params);
    if (!list) throw new TypeError("not a URLSearchParams");
    return list;
  }

  function writeBack(params) {
    const owner = searchParamsOwners.get(params);
    if (owner) {
      const query = formSerialize(listOf(params));
      urlParts.set(owner, urlSet(urlParts.get(owner).href, "search", query));
    }
  }

  class URLSearchParams {
    constructor(init = "") {
      let list = [];
      if (init instanceof URLSearchParams) {
        list = listOf(init).map(([name, value]) => [name, value]);
      } else if (typeof init === "object" && init !== null && typeof init[Symbol.iterator] === "function") {
        for (const pair of init) {
          const items = [...pair];
          if (items.length !== 2) throw new TypeError("URLSearchParams: each pair must have two items");
          list.push([String(items[0]), String(items[1])]);
        }
      } else if (typeof init === "object" && init !== null) {
        for (const name of Object.keys(init)) list.push([name, String(init[name])]);
      } else {
        const text = String(init);
        list = formParse(text.startsWith("?") ? text.slice(1) : text);
      }
      searchParamsLists.set(this, list);
    }

    get size() {
      return listOf(this).length;
    }

    append(name, value) {
      listOf(this).push([String(name), String(value)]);
      writeBack(this);
    }

    delete(name, value) {
      name = String(name);
      const list = listOf(this);
      const keep = list.filter(([n, v]) => n !== name || (value !== undefined && v !== String(value)));
      list.splice(0, list.length, ...keep);
      writeBack(this);
    }

    get(name) {
      name = String(name);
      const pair = listOf(this).find(([n]) => n === name);
      return pair ? pair[1] : null;
    }

    getAll(name) {
      name = String(name);
      return listOf(this).filter(([n]) => n === name).map(([, v]) => v);
    }

    has(name, value) {
      name = String(name);
      return listOf(this).some(([n, v]) => n === name && (value === undefined || v === String(value)));
    }

    set(name, value) {
      name = String(name);
      value = String(value);
      const list = listOf(this);
      const index = list.findIndex(([n]) => n === name);
      if (index < 0) {
        list.push([name, value]);
      } else {
        list[index][1] = value;
        const keep = list.filter(([n], i) => i <= index || n !== name);
        list.splice(0, list.length, ...keep);
      }
      writeBack(this);
    }

    sort() {
      const list = listOf(this);
      const sorted = list
        .map((pair, i) => [pair, i])
        .sort(([a, i], [b, j]) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : i - j))
        .map(([pair]) => pair);
      list.splice(0, list.length, ...sorted);
      writeBack(this);
    }

    forEach(callback, thisArg) {
      for (const [name, value] of listOf(this)) callback.call(thisArg, value, name, this);
    }

    *entries() {
      for (const [name, value] of listOf(this)) yield [name, value];
    }

    *keys() {
      for (const [name] of listOf(this)) yield name;
    }

    *values() {
      for (const [, value] of listOf(this)) yield value;
    }

    [Symbol.iterator]() {
      return this.entries();
    }

    toString() {
      return formSerialize(listOf(this));
    }
  }

  function partsOf(url) {
    const parts = urlParts.get(url);
    if (!parts) throw new TypeError("not a URL");
    return parts;
  }

  // After the search changes, the URL's searchParams reads it again.
  function refreshSearchParams(url) {
    const params = urlSearchParams.get(url);
    if (params) {
      const list = listOf(params);
      list.splice(0, list.length, ...formParse(partsOf(url).search.slice(1)));
    }
  }

  class URL {
    constructor(url, base) {
      urlParts.set(this, urlParse(String(url), base === undefined ? undefined : String(base)));
    }

    static canParse(url, base) {
      try {
        urlParse(String(url), base === undefined ? undefined : String(base));
        return true;
      } catch {
        return false;
      }
    }

    static parse(url, base) {
      try {
        return new URL(url, base);
      } catch {
        return null;
      }
    }

    get origin() {
      return partsOf(this).origin;
    }

    get searchParams() {
      let params = urlSearchParams.get(this);
      if (!params) {
        params = new URLSearchParams(partsOf(this).search);
        searchParamsOwners.set(params, this);
        urlSearchParams.set(this, params);
      }
      return params;
    }

    toString() {
      return partsOf(this).href;
    }

    toJSON() {
      return partsOf(this).href;
    }
  }

  for (const part of ["href", "protocol", "username", "password", "host", "hostname", "port", "pathname", "search", "hash"]) {
    Object.defineProperty(URL.prototype, part, {
      get() {
        return partsOf(this)[part];
      },
      set(value) {
        urlParts.set(this, urlSet(partsOf(this).href, part, String(value)));
        if (part === "href" || part === "search") refreshSearchParams(this);
      },
      configurable: true,
      enumerable: true,
    });
  }

  globalThis.URL = URL;
  globalThis.URLSearchParams = URLSearchParams;
});
