// Installed by asentry, which overwrites it: `asentry remove opencode` takes it out.
//
// Passes what OpenCode does to asentry, which picks what to report.
import { spawn } from "node:child_process"

const command = [] // filled in by asentry

const types = [
  "session.created",
  "session.renamed",
  "session.execution.started",
  "session.execution.succeeded",
  "session.execution.failed",
  "session.step.started",
  "session.step.ended",
  "session.text.ended",
  "permission.asked",
  "permission.replied",
  "form.created",
  "form.replied",
  "form.cancelled",
]

// How many milliseconds a permission or a form may take to be answered by
// itself, as with `opencode --auto`, before the user is told of it.
const patience = 1000

export default {
  id: "asentry",
  setup(ctx) {
    const stop = new AbortController()
    void watch(ctx, stop.signal).catch(() => {})
    return () => stop.abort()
  },
}

async function watch(ctx, signal) {
  // What is known of the sessions at work: how they were when the turn began, what
  // they were called since, what was said last, and what the turn took.
  const sessions = new Map()
  // The permissions and forms that wait for an answer.
  const waits = new Map()
  signal.addEventListener("abort", () => waits.forEach(clearTimeout))

  // One report at a time, so that they arrive in order.
  let last = Promise.resolve()
  const send = (event) => (last = last.then(() => report(event)))

  const find = (id) => ctx.session.get({ sessionID: id }).catch(() => undefined)

  for await (const event of ctx.event.subscribe({ types, signal })) {
    const { type, data } = event

    if (type === "permission.replied" || type === "form.replied" || type === "form.cancelled") {
      const wait = data.requestID ?? data.id
      clearTimeout(waits.get(wait))
      waits.delete(wait)
      continue
    }

    const id = data.sessionID ?? data.form?.sessionID

    let known = sessions.get(id)

    // OpenCode names a session in the background, which can take longer than its
    // first turn. So this is passed on too, for an event that was sent before.
    if (type === "session.renamed") {
      if (known) known.title = data.title

      const session = await (known?.session ?? find(id))
      const directory = session?.location?.directory ?? event.location?.directory
      if (directory === ctx.location.directory) send({ type, data, directory, title: data.title })
      continue
    }

    // Looked up at the start, as OpenCode may be about to exit at the end.
    if (!known) sessions.set(id, (known = { session: find(id), text: "", turn: undefined }))

    if (type === "session.execution.started") {
      known.turn = { started: event.created, steps: [] }
      continue
    }
    if (type === "session.step.started") {
      if (known.turn) known.turn.model = data.model
      continue
    }
    if (type === "session.step.ended") {
      known.turn?.steps.push({ tokens: data.tokens, cost: data.cost })
      continue
    }
    if (type === "session.text.ended") {
      known.text = data.text
      continue
    }
    if (type.startsWith("session.execution.")) sessions.delete(id)

    // A copy of the plugin runs in every directory OpenCode has open, and each is
    // given the events of all of them.
    const session = await known.session
    const directory = session?.location?.directory ?? event.location?.directory
    if (directory !== ctx.location.directory) continue

    const told = {
      type,
      data,
      directory,
      parentID: session?.parentID,
      title: known.title ?? session?.title,
      text: known.text,
      turn: known.turn && { ...known.turn, until: event.created },
      before: session && { tokens: session.tokens, cost: session.cost, model: session.model },
    }

    if (type === "permission.asked" || type === "form.created") {
      const wait = data.id ?? data.form.id
      waits.set(
        wait,
        setTimeout(() => {
          waits.delete(wait)
          send(told)
        }, patience),
      )
      continue
    }

    send(told)
  }
}

// report resolves once asentry has the event.
function report(event) {
  return new Promise((resolve) => {
    const child = spawn(command[0], command.slice(1), { detached: true, stdio: ["pipe", "ignore", "ignore"] })
    child.on("error", resolve)
    child.on("close", resolve)
    child.stdin.on("error", () => {})
    child.stdin.end(JSON.stringify(event))
    child.unref()
  })
}
