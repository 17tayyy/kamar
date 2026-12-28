// The models by the names Claude Code gives the latest of each, so that none gets old here.
export const models = ["fable", "opus", "sonnet", "haiku"];

// modelName is a model as people say it: claude-opus-5-5 is Opus 5.5.
export function modelName(model: string): string {
  const id = /^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?!\d)/.exec(model);
  if (id) return id[1][0].toUpperCase() + id[1].slice(1) + " " + id[2] + (id[3] ? "." + id[3] : "");
  return models.includes(model) ? model[0].toUpperCase() + model.slice(1) : model;
}
