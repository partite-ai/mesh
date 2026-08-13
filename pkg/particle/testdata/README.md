# Test fixtures

`hello.particle` is a tiny self-contained `.particle` artifact used by
mesh's particle integration tests. It declares:

- One tool, `greet(who)` → returns `{"greeting": "hello <who>"}`.
- No capabilities (no http, no credentials, no sockets).

The TypeScript source it was built from:

```typescript
export default {
  name: "hello",
  description: "Tiny hello-world particle for mesh integration tests.",
  version: "1.0.0",
  capabilities: {},
  tools: {
    greet: {
      description: "Return a greeting for the supplied name.",
      inputSchema: {
        type: "object",
        properties: { who: { type: "string" } },
        required: ["who"],
      },
      handler: async ({ who }: { who: string }) => {
        return { greeting: "hello " + who };
      },
    },
  },
};
```

To rebuild:

1. Install the particle CLI: `go install github.com/partite-ai/particles/cmd/particle@latest`
2. Drop the snippet above into `Particlefile.ts` in an empty directory.
3. Run `particle build --pack -y` in that directory.
4. Copy the resulting `hello-1.0.0.particle` here, renaming to `hello.particle`.
