// Records what each prompt changed, for the gecko viewer's turns view.
import { spawnSync } from "node:child_process";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

export default function (pi: ExtensionAPI) {
	// Synchronous, so the snapshot is taken before the agent goes on.
	const hook = (event: "start" | "end", ctx: ExtensionContext, prompt?: string) => {
		spawnSync("gecko", ["hook", event, "pi"], {
			input: JSON.stringify({ session_id: ctx.sessionManager.getSessionId(), cwd: ctx.cwd, prompt }),
			stdio: ["pipe", "ignore", "ignore"],
			timeout: 10_000,
		});
	};
	pi.on("before_agent_start", async (event, ctx) => hook("start", ctx, event.prompt));
	pi.on("session_shutdown", async (_event, ctx) => hook("end", ctx));
	pi.on("agent_settled", async (_event, ctx) => hook("end", ctx));
}
