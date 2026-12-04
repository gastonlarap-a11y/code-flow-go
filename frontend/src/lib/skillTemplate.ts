/**
 * The SKILL.md a new custom skill starts with. Its `name:` is the skill's folder name: Claude Code
 * and Codex both identify a skill by that field, and a template that said `my-skill` for every
 * skill left two skills under one name until the user noticed and edited it.
 */
export function skillTemplate(name: string): string {
  return `---\nname: ${name}\ndescription: What this skill does and when to use it.\n---\n\n# ${name}\n\nInstructions for the model…\n`;
}

const FRONTMATTER = /^---\r?\n[\s\S]*?\r?\n---\r?\n?/;

/** A markdown file without its YAML frontmatter, for the preview: the frontmatter is metadata. */
export function withoutFrontmatter(markdown: string): string {
  return markdown.replace(FRONTMATTER, "");
}
