// Runs asentry's OpenCode plugin as OpenCode does: a copy of it for each of two
// directories, both given every event. The plugin reports to a program that
// prints what it is given.
import plugin from "./asentry.mjs"

const sessions = {
  one: { id: "one", location: { directory: "/one" }, cost: 5, tokens: { input: 7 }, model: { id: "m0" } },
  two: { id: "two", title: "second", location: { directory: "/two" } },
  sub: { id: "sub", parentID: "one", location: { directory: "/one" } },
}

const listeners = []

function open(directory) {
  return {
    location: { directory },
    session: {
      get: async ({ sessionID }) => sessions[sessionID] ?? Promise.reject(new Error("no such session")),
    },
    event: {
      async *subscribe({ types, signal }) {
        const queue = []
        let wake = () => {}
        listeners.push((e) => {
          if (types.includes(e.type)) queue.push(e)
          wake()
        })
        while (!signal.aborted) {
          while (queue.length) yield queue.shift()
          await new Promise((resolve) => (wake = resolve))
        }
      },
    },
  }
}

const stops = [plugin.setup(open("/one")), plugin.setup(open("/two"))]
let clock = 1000
const emit = (type, data, location) => {
  clock += 10
  listeners.forEach((l) => l({ type, data, location, created: clock }))
}
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms))
await pause(50)

emit("session.execution.started", { sessionID: "one" })
emit("session.execution.started", { sessionID: "two" })
emit("session.step.started", { sessionID: "one", model: { id: "m1" } })
emit("session.step.ended", { sessionID: "one", cost: 1, tokens: { input: 2 } })
emit("session.renamed", { sessionID: "one", title: "renamed" })
emit("session.renamed", { sessionID: "idle", title: "nobody asked" })
emit("session.text.ended", { sessionID: "one", text: "first" })
emit("session.text.ended", { sessionID: "two", text: "from two" })
emit("session.text.ended", { sessionID: "one", text: "from one" })
emit("session.execution.succeeded", { sessionID: "one" })
emit("session.execution.succeeded", { sessionID: "two" })
await pause(500)

// OpenCode can take longer to name a session than its first turn does.
emit("session.renamed", { sessionID: "two", title: "late" })
await pause(500)

// Another turn doesn't repeat what the one before said.
emit("session.execution.started", { sessionID: "one" })
emit("session.execution.failed", { sessionID: "one", error: { type: "t", message: "m" } })
await pause(500)

emit("session.execution.succeeded", { sessionID: "sub" })
await pause(500)

// Answered by itself, and not.
emit("permission.asked", { id: "p1", sessionID: "one", action: "shell", resources: ["ls"] })
emit("permission.replied", { requestID: "p1", sessionID: "one" })
emit("form.created", { form: { id: "f1", sessionID: "one", title: "auto", fields: [] } })
emit("form.cancelled", { id: "f1", sessionID: "one" })
emit("permission.asked", { id: "p2", sessionID: "two", action: "shell", resources: ["ls"] })
await pause(1500)

// A session that can't be looked up is told by where the event is from.
emit("form.created", { form: { id: "f2", sessionID: "gone", title: "ask", fields: [] } }, { directory: "/two" })
await pause(1500)

emit("permission.asked", { id: "p3", sessionID: "one", action: "shell", resources: ["late"] })
await pause(50)
stops.forEach((stop) => stop())
await pause(1500)
process.exit(0)
