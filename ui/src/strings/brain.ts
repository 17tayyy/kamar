// The words of the brain: what it does, its history, its health and its notes.

export const en = {
  "upkeep.m.closedAfter": "{state} on {when}, after the note was last updated on {asOf}",
  "upkeep.m.closedSays": "{state} since {when}, but the note says “{word}”",
  "upkeep.m.confused": "a piece of kamar's work said it confused it",
  "upkeep.m.confusedWhy": "a piece of kamar's work said it confused it: {why}",
  "upkeep.m.deleted": "deleted or moved in {commit} on {when}, after the note was last updated on {asOf}",
  "upkeep.m.link": "links to a note that does not exist",
  "upkeep.m.noIssue": "not found in Linear",
  "upkeep.m.notFound": "not found in the project's repositories",
  "upkeep.m.parse": "the note cannot be read: {why}",
  "upkeep.m.tag": "a spelling of the tag {tag}, which {n} notes use: use that one",
  "upkeep.m.unpushed": "the commit is on no remote branch: squashed, rebased or never pushed",
};

export const es: Record<keyof typeof en, string> = {
  "upkeep.m.closedAfter": "{state} el {when}, después de la última versión de la nota ({asOf})",
  "upkeep.m.closedSays": "{state} desde el {when}, pero la nota dice «{word}»",
  "upkeep.m.confused": "un trabajo de kamar dijo que lo confundió",
  "upkeep.m.confusedWhy": "un trabajo de kamar dijo que lo confundió: {why}",
  "upkeep.m.deleted": "se borró o se movió en {commit} el {when}, después de la última versión de la nota ({asOf})",
  "upkeep.m.link": "enlaza a una nota que no existe",
  "upkeep.m.noIssue": "no está en Linear",
  "upkeep.m.notFound": "no está en los repos del proyecto",
  "upkeep.m.parse": "la nota no se puede leer: {why}",
  "upkeep.m.tag": "una variante de la etiqueta {tag}, que usan {n} notas: usa esa",
  "upkeep.m.unpushed": "el commit no está en ninguna rama remota: se aplastó, se rebasó o nunca se subió",
};
