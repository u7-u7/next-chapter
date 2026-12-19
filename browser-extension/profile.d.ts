export const fields: readonly (readonly [string, readonly string[], readonly string[]])[]
export function fieldValue(profile: Map<string, string>, item: { key: string; type: string }): string | undefined
export function parseProfile(text: string): Map<string, string>
