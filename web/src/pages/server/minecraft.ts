import type { Server } from '../../lib/types'

/** Whether a server looks like a Minecraft Java server: its egg asks for the EULA or a Java version, or it starts a jar. */
export function isMinecraftJava(server: Server): boolean {
  const features = server.egg_features ?? []
  return features.includes('eula') || features.includes('java_version') || /\bjava\b.*-jar\b/.test(server.invocation)
}
