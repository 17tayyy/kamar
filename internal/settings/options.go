package settings

// Option is one of kamar's own settings: where /api/settings has it, the page of Settings it is on, whether it goes
// under Advanced there, and what it is called and changes, in each language of the apps.
type Option struct {
	// Key is its path in /api/settings, such as prompt_notes.max.
	Key  string `json:"key"`
	Page string `json:"page"`
	// Advanced ones go folded, at the end of their page.
	Advanced bool `json:"advanced,omitempty"`
	// Percent says the value is a share from 0 to 1 that the apps show and take in percent.
	Percent bool `json:"percent,omitempty"`
	En      Text `json:"en"`
	Es      Text `json:"es"`
}

// Text is an option in one language: its name, one plain sentence or two of what changes when it is touched, the
// unit of its value, if any, and, where the value alone says little, its default in words.
type Text struct {
	Label   string `json:"label"`
	Desc    string `json:"desc"`
	Unit    string `json:"unit,omitempty"`
	Default string `json:"default,omitempty"`
}

// The pages of Settings options are on.
const (
	PageFactory   = "factory"
	PageComputers = "computers"
	PageServer    = "server"
	PageChat      = "chat"
	PageBrain     = "brain"
	PageLinear    = "linear"
	PageErrors    = "errors"
	PageNotify    = "notifications"
	PageLanguage  = "language"
	PageLooks     = "appearance"
	PageInbox     = "inbox"
)

// Options are all of kamar's own settings, in the order Settings shows them.
var Options = []Option{
	// The factory: what kamar does on its own.
	{Key: "autostart.on", Page: PageFactory,
		En: Text{Label: "Start automatic tasks on their own",
			Desc: "On, the automatic tasks of the backlog start in its order, once what each goes after is in, its computer has room and the plan is below the thresholds that pause the queue. Off, every task waits for you to start it."},
		Es: Text{Label: "Arrancar solas las tareas automáticas",
			Desc: "Encendido, las tareas automáticas del backlog arrancan por su orden, en cuanto ha entrado lo que va antes de cada una, su ordenador tiene hueco y el plan está por debajo de los umbrales que pausan la cola. Apagado, todas esperan a que las arranques tú."}},
	{Key: "autostart.manual", Page: PageFactory,
		En: Text{Label: "Take the manual ones too", Desc: "With the switch on, the manual tasks of the backlog also start in order, as if they were automatic."},
		Es: Text{Label: "Tirar también de las manuales", Desc: "Con el interruptor encendido, las tareas manuales del backlog también salen por orden, como si fueran automáticas."}},
	{Key: "autostart.linear", Page: PageFactory,
		En: Text{Label: "Issues from Linear come in automatic", Desc: "On, the tasks of the issues kamar takes from Linear start on their own; off, they wait for you, as manual ones."},
		Es: Text{Label: "Las issues de Linear entran como automáticas", Desc: "Encendido, las tareas de las issues que kamar coge de Linear salen solas; apagado, te esperan, como las manuales."}},
	{Key: "autostart.fallback", Page: PageFactory,
		En: Text{Label: "While its computer is off", Desc: "Where an automatic task runs while the computer it is for is off: it waits for it, or it goes to kamar's server or another computer.",
			Default: "Wait for it"},
		Es: Text{Label: "Si su ordenador está apagado", Desc: "Dónde corre una tarea automática mientras el ordenador al que va está apagado: lo espera, o va al servidor de kamar o a otro ordenador.",
			Default: "Esperarlo"}},
	{Key: "ci_fix", Page: PageFactory,
		En: Text{Label: "Fix the CI of their pull requests",
			Desc: "When the CI of a task's pull request fails, or it conflicts with its base, its agent goes on with what failed or merges the base, twice at most. Off, the pull request stays as it is and waits for you."},
		Es: Text{Label: "Arreglar el CI de sus pull requests",
			Desc: "Cuando el CI del pull request de una tarea falla, o choca con su base, su agente sigue con lo que falló o mergea la base, dos veces como mucho. Apagado, el pull request se queda como está y te espera."}},
	{Key: "pull_decisions.on", Page: PageFactory,
		En: Text{Label: "Ask about the decisions of pull requests",
			Desc: "Each decision a pull request made without anyone asking comes to the Inbox as a question: leave it, change it or talk it over. What you decide is proposed as a note of your brain."},
		Es: Text{Label: "Preguntar por las decisiones de los pull requests",
			Desc: "Cada decisión que un pull request tomó sin que nadie la pidiera llega a la Bandeja como pregunta: dejarla, cambiarla o hablarla. Lo que decidas se propone como nota de tu cerebro."}},
	{Key: "pull_decisions.kinds", Page: PageFactory,
		En: Text{Label: "Which decisions", Desc: "The kinds of decision kamar asks about: product, design, technical. The rest stay as text in the pull request's brief."},
		Es: Text{Label: "Qué decisiones", Desc: "De qué tipos son las decisiones por las que pregunta: producto, diseño, técnicas. Las demás se quedan como texto en el resumen del pull request."}},

	// Where it works.
	{Key: "machine", Page: PageComputers,
		En: Text{Label: "New tasks run on", Desc: "Where a new task goes, also those from Claude Code and Linear, unless it says otherwise.", Default: "kamar's server"},
		Es: Text{Label: "Las tareas nuevas van a", Desc: "Dónde va una tarea nueva, también las de Claude Code y Linear, salvo que diga otra cosa.", Default: "El servidor de kamar"}},
	{Key: "ready_every", Page: PageComputers, Advanced: true,
		En: Text{Label: "Bring ready worktrees up to date every", Unit: "minutes",
			Desc: "How often a free computer makes ready, or brings up to date, the worktree of each repository that keeps one. Less keeps them fresher and fetches more often."},
		Es: Text{Label: "Poner al día los worktrees preparados cada", Unit: "minutos",
			Desc: "Cada cuánto un ordenador libre prepara, o pone al día, el worktree de cada repositorio que lo tiene. Menos los tiene más al día y hace fetch más a menudo."}},
	{Key: "oom_score_adj", Page: PageComputers, Advanced: true,
		En: Text{Label: "Kill agents first when memory runs out",
			Desc: "The oom_score_adj, from 0 to 1000, of the agents, gates and conversations kamar starts: the higher, the sooner Linux kills them, and not kamar itself, when the computer runs out of memory. 0 leaves them as any other program."},
		Es: Text{Label: "Matar antes a los agentes si falta memoria",
			Desc: "El oom_score_adj, de 0 a 1000, de los agentes, gates y conversaciones que arranca kamar: cuanto más alto, antes los mata Linux, y no a kamar, cuando el ordenador se queda sin memoria. Con 0 son un programa más."}},
	{Key: "update.max_hold", Page: PageServer,
		En: Text{Label: "Longest hold for an update",
			Desc: "While a new version waits, the server starts no task or conversation of its own for up to this long, such as 15m, so that it can update; your computers go on. Past it, the server goes on and updates once nothing runs there."},
		Es: Text{Label: "Retención máxima por una actualización",
			Desc: "Mientras espera una versión nueva, el servidor no empieza tareas ni conversaciones propias durante como mucho este tiempo, por ejemplo 15m, para poder actualizarse; tus ordenadores siguen. Pasado ese tiempo, sigue y se actualiza cuando no quede nada en él."}},
	{Key: "update.machine_hold", Page: PageServer,
		En: Text{Label: "Longest wait for a computer to update",
			Desc: "A computer of yours with an older kamar than the server's takes no new tasks for up to this long, such as 1h, to update first. Past it, it takes tasks again and updates once it is free."},
		Es: Text{Label: "Espera máxima para actualizar un ordenador",
			Desc: "Un ordenador tuyo con un kamar más viejo que el del servidor no coge tareas nuevas durante como mucho este tiempo, por ejemplo 1h, para actualizarse antes. Pasado ese tiempo, vuelve a cogerlas y se actualiza en cuanto se quede libre."}},
	{Key: "chat.server_slots", Page: PageChat,
		En: Text{Label: "Conversations on the server", Desc: "How many conversations run at once on kamar's server when none of your computers has room. 0 runs none there."},
		Es: Text{Label: "Conversaciones en el servidor", Desc: "Cuántas conversaciones corren a la vez en el servidor de kamar cuando ningún ordenador tuyo tiene hueco. Con 0 no corre ninguna allí."}},
	{Key: "chat.permission", Page: PageChat,
		En: Text{Label: "Permissions of a new conversation", Desc: "The permission mode a new conversation starts in; each one can choose another."},
		Es: Text{Label: "Permisos de una conversación nueva", Desc: "El modo de permisos con el que empieza una conversación nueva; cada una puede elegir otro."}},
	{Key: "chat.idle", Page: PageChat,
		En: Text{Label: "Stops after", Desc: "How long Claude Code waits for you before it stops, such as 30m or 2h; your next message starts it again where it was."},
		Es: Text{Label: "Se para tras", Desc: "Cuánto te espera Claude Code antes de pararse, por ejemplo 30m o 2h; tu siguiente mensaje lo arranca donde estaba."}},
	{Key: "chat.attach_mb", Page: PageChat,
		En: Text{Label: "Files a message carries", Unit: "MB", Desc: "The most megabytes of files a message may carry, from 1 to 40. kamar keeps a copy of each until the conversation is closed."},
		Es: Text{Label: "Archivos por mensaje", Unit: "MB", Desc: "Los megas de archivos que puede llevar un mensaje, de 1 a 40. kamar guarda una copia de cada uno hasta que se cierra la conversación."}},
	{Key: "chat.dictation", Page: PageChat,
		En: Text{Label: "Dictation", Desc: "A microphone in the message box, only where the browser turns speech into text on the device itself: no audio leaves it."},
		Es: Text{Label: "Dictado", Desc: "Un micrófono en la caja del mensaje, solo donde el navegador pasa la voz a texto en el propio dispositivo: el audio no sale de él."}},

	// What it knows: the brain.
	{Key: "learn", Page: PageBrain,
		En: Text{Label: "Learn from each task",
			Desc: "When a task ends, its agent proposes notes for your brain with what it learned, each weighed against your closest notes. It takes one or two more short turns per task. Off, tasks propose nothing."},
		Es: Text{Label: "Aprender de cada tarea",
			Desc: "Al acabar una tarea, su agente propone notas para tu cerebro con lo que aprendió, cada una contrastada con tus notas más parecidas. Cuesta uno o dos turnos cortos más por tarea. Apagado, las tareas no proponen nada."}},
	{Key: "learn_notes", Page: PageBrain,
		En: Text{Label: "Notes per task", Desc: "The most notes a task proposes from what it learned, from 1 to 10."},
		Es: Text{Label: "Notas por tarea", Desc: "Cuántas notas puede proponer como mucho una tarea con lo que aprendió, de 1 a 10."}},
	{Key: "review_notes", Page: PageBrain,
		En: Text{Label: "Keep what tasks learn without asking you",
			Desc: "A reviewer checks each project note a task proposed against the code and your brain, and kamar keeps those it approves. Off, every proposed note waits for you in the Inbox. Your preferences and changes to notes you have always wait for you."},
		Es: Text{Label: "Guardar sin preguntarte lo que aprenden las tareas",
			Desc: "Un revisor contrasta cada nota de proyecto que propone una tarea con el código y tu cerebro, y kamar guarda las que aprueba. Apagado, todas las notas propuestas te esperan en la Bandeja. Tus preferencias y los cambios a notas que ya tienes siempre te esperan."}},
	{Key: "brain.on", Page: PageBrain,
		En: Text{Label: "Check the notes against what they cite",
			Desc: "Every half hour kamar checks each note against the code, issues and notes it cites, and when one contradicts its source an agent drafts the fix for you. Off, it only checks when you ask in the Brain."},
		Es: Text{Label: "Comprobar las notas con lo que citan",
			Desc: "Cada media hora kamar contrasta cada nota con el código, las issues y las notas que cita, y cuando una contradice su fuente un agente te prepara el arreglo. Apagado, solo lo comprueba cuando lo pides en el Cerebro."}},
	{Key: "brain.fixes_per_day", Page: PageBrain,
		En: Text{Label: "Fixes a day at most", Desc: "How many fixes of notes its agents draft each day, at most, so that checking the brain does not spend much of the plan."},
		Es: Text{Label: "Arreglos al día como mucho", Desc: "Cuántos arreglos de notas preparan sus agentes cada día, como mucho, para que comprobar el cerebro no gaste mucho plan."}},
	{Key: "brain.index_kb", Page: PageBrain, Advanced: true,
		En: Text{Label: "Size of each shelf's index", Unit: "KB",
			Desc: "The most each shelf's MEMORY.md takes, which Claude Code reads at the start of every session; the notes that do not fit are summed up by tag. From 2 to 24."},
		Es: Text{Label: "Tamaño del índice de cada estante", Unit: "KB",
			Desc: "Lo que ocupa como mucho el MEMORY.md de cada estante, que Claude Code lee al empezar cada sesión; las notas que no caben se resumen por etiqueta. De 2 a 24."}},
	{Key: "librarian.on", Page: PageBrain,
		En: Text{Label: "Librarian",
			Desc: "Once a day an agent tidies every shelf of the brain: what is mechanical, such as merging duplicates or archiving unused notes, it does on its own and you can undo; what changes what a note says, it proposes."},
		Es: Text{Label: "Bibliotecario",
			Desc: "Una vez al día un agente ordena cada estante del cerebro: lo mecánico, como unir notas repetidas o archivar las que no se usan, lo hace solo y lo puedes deshacer; lo que cambia lo que dice una nota, lo propone."}},
	{Key: "librarian.at", Page: PageBrain,
		En: Text{Label: "Librarian's time of day", Desc: "When the librarian runs each day, in your time zone, once the plan lets agents start."},
		Es: Text{Label: "Hora del bibliotecario", Desc: "Cuándo pasa el bibliotecario cada día, en tu zona horaria, en cuanto el plan deja arrancar agentes."}},
	{Key: "librarian.notes_per_day", Page: PageBrain, Advanced: true,
		En: Text{Label: "Notes the librarian looks at a day", Desc: "How many notes of each shelf its agents read each day, at most. More keeps the brain tidier and spends more of the plan."},
		Es: Text{Label: "Notas que mira el bibliotecario al día", Desc: "Cuántas notas de cada estante leen sus agentes cada día, como mucho. Más lo tiene más ordenado y gasta más plan."}},
	{Key: "librarian.idle_weeks", Page: PageBrain, Advanced: true,
		En: Text{Label: "Archive after weeks unused", Unit: "weeks", Desc: "The librarian archives a note no task was given and no session read in these weeks. Never a preference."},
		Es: Text{Label: "Archivar tras semanas sin uso", Unit: "semanas", Desc: "El bibliotecario archiva una nota que ninguna tarea recibió y ninguna sesión leyó en estas semanas. Nunca una preferencia."}},
	{Key: "prompt_notes.on", Page: PageBrain,
		En: Text{Label: "Bring the notes each message is about",
			Desc: "With each of your messages in a Claude Code session, kamar tells the session the name and description of the notes your message is about, each once. Your message is not kept."},
		Es: Text{Label: "Traer las notas de las que trata cada mensaje",
			Desc: "Con cada mensaje tuyo en una sesión de Claude Code, kamar le da a la sesión el nombre y la descripción de las notas de las que trata, cada una una vez. Tu mensaje no se guarda."}},
	{Key: "prompt_notes.max", Page: PageBrain,
		En: Text{Label: "Notes per message", Desc: "The most notes a message brings, from 1 to 10."},
		Es: Text{Label: "Notas por mensaje", Desc: "Cuántas notas trae un mensaje como mucho, de 1 a 10."}},
	{Key: "prompt_notes.min_score", Page: PageBrain, Advanced: true,
		En: Text{Label: "How closely a note must match a message",
			Desc: "From 2 to 50. Higher brings fewer notes; lower brings notes that only share a common word with the message."},
		Es: Text{Label: "Cuánto tiene que encajar una nota con un mensaje",
			Desc: "De 2 a 50. Más trae menos notas; menos trae notas que solo comparten una palabra corriente con el mensaje."}},
	{Key: "prompt_notes.best_share", Page: PageBrain, Advanced: true, Percent: true,
		En: Text{Label: "Share of the best note's score", Unit: "%",
			Desc: "From 10 to 100. A note also has to reach this share of the score of the note that matches the message best. Lower brings more notes to a message about several things at once."},
		Es: Text{Label: "Parte de la puntuación de la mejor nota", Unit: "%",
			Desc: "De 10 a 100. Una nota también tiene que llegar a esta parte de la puntuación de la que mejor encaja con el mensaje. Menos trae más notas a un mensaje que habla de varias cosas a la vez."}},
	{Key: "note_use.search_off", Page: PageBrain, Advanced: true,
		En: Text{Label: "Leave utility out of the search",
			Desc: "On, notes come in by how well they match alone. Off, the notes a message brings, a task's first notes and search_notes move up when they helped tasks and down when they confused them."},
		Es: Text{Label: "Que la utilidad no mueva el buscador",
			Desc: "Encendido, las notas salen solo por lo bien que encajan. Apagado, las notas de cada mensaje, las primeras de una tarea y search_notes suben si ayudaron a las tareas y bajan si las confundieron."}},
	{Key: "note_use.search_weight", Page: PageBrain, Advanced: true, Percent: true,
		En: Text{Label: "How much utility moves a note", Unit: "%", Desc: "From 1 to 50. A note moves at most this share of its score: it only passes another that scores within that much."},
		Es: Text{Label: "Cuánto mueve la utilidad una nota", Unit: "%", Desc: "De 1 a 50. Una nota se mueve como mucho esta parte de su puntuación: solo adelanta a otra que puntúe dentro de ese margen."}},
	{Key: "note_use.unused_weeks", Page: PageBrain, Advanced: true,
		En: Text{Label: "Weeks before a note counts as unused", Unit: "weeks", Desc: "In Trust › Notes, a note no task received in these weeks shows as unused. Nothing is archived for it."},
		Es: Text{Label: "Semanas para dar una nota por no usada", Unit: "semanas", Desc: "En Confianza › Notas, una nota que ninguna tarea recibió en estas semanas sale como no usada. No se archiva nada por ello."}},
	{Key: "note_use.repeat_score", Page: PageBrain, Advanced: true,
		En: Text{Label: "How closely a finding must match a note to repeat it",
			Desc: "From 10 to 500. A reviewer's finding counts as repeating a note its task had received when the note scores this for the finding's file and words. Higher counts fewer."},
		Es: Text{Label: "Cuánto tiene que encajar un hallazgo con una nota para repetirla",
			Desc: "De 10 a 500. Un hallazgo del revisor cuenta como que repite una nota que su tarea había recibido cuando la nota llega a esto por el fichero y las palabras del hallazgo. Más cuenta menos."}},
	{Key: "note_use.half_life_weeks", Page: PageBrain, Advanced: true,
		En: Text{Label: "Weeks for a note's marks to weigh half", Unit: "weeks",
			Desc: "A note's utility counts what tasks and sessions did with it; each mark weighs half after these weeks, a quarter after twice as many."},
		Es: Text{Label: "Semanas para que las marcas de una nota pesen la mitad", Unit: "semanas",
			Desc: "La utilidad de una nota cuenta lo que hicieron con ella las tareas y las sesiones; cada marca pesa la mitad pasadas estas semanas, y un cuarto pasado el doble."}},
	{Key: "note_use.ignored_after", Page: PageBrain, Advanced: true,
		En: Text{Label: "Tasks before an unused note counts as ignored", Unit: "tasks",
			Desc: "In Trust › Notes, a note given to this many tasks that no session read and no task said it used shows as ignored."},
		Es: Text{Label: "Tareas para dar por ignorada una nota que nadie usa", Unit: "tareas",
			Desc: "En Confianza › Notas, una nota que recibieron estas tareas o más, que ninguna sesión leyó y ninguna tarea dijo usar, sale como ignorada."}},
	{Key: "strange.model", Page: PageBrain, Advanced: true,
		En: Text{Label: "Model of the brain's agents", Desc: "The Claude model of the agents that fix notes and of the librarian's, such as sonnet or opus.", Default: "Claude Code's own"},
		Es: Text{Label: "Modelo de los agentes del cerebro", Desc: "El modelo de Claude de los agentes que arreglan notas y de los del bibliotecario, como sonnet u opus.", Default: "El de Claude Code"}},
	{Key: "strange.effort", Page: PageBrain, Advanced: true,
		En: Text{Label: "Effort of the brain's agents", Desc: "kamar.yaml still takes it, but it changes nothing now: each agent of the brain has its own effort.", Default: "None"},
		Es: Text{Label: "Esfuerzo de los agentes del cerebro", Desc: "kamar.yaml aún lo admite, pero ahora no cambia nada: cada agente del cerebro tiene su propio esfuerzo.", Default: "Ninguno"}},

	// Connections.
	{Key: "linear.label", Page: PageLinear,
		En: Text{Label: "Label", Desc: "An open issue with this label, in the team of one of your repositories, becomes a task."},
		Es: Text{Label: "Etiqueta", Desc: "Una issue abierta con esta etiqueta, en el equipo de uno de tus repositorios, se convierte en una tarea."}},
	{Key: "linear.every", Page: PageLinear,
		En: Text{Label: "Look for issues every", Desc: "How often kamar asks Linear for new labeled issues, 30s at least. Less brings them sooner and asks Linear more.", Default: "2m"},
		Es: Text{Label: "Buscar issues cada", Desc: "Cada cuánto pregunta kamar a Linear por issues nuevas con la etiqueta, 30s como poco. Menos las trae antes y pregunta más a Linear.", Default: "2m"}},
	{Key: "linear.plan", Page: PageLinear,
		En: Text{Label: "Plan each issue before working on it",
			Desc: "On, an agent turns each issue into a task ready for an agent, or asks you when the issue is not clear. Off, the task is the issue as it is."},
		Es: Text{Label: "Preparar cada issue antes de trabajarla",
			Desc: "Encendido, un agente convierte cada issue en una tarea lista para un agente, o te pregunta si la issue no está clara. Apagado, la tarea es la issue tal cual."}},
	{Key: "error_trackers", Page: PageErrors,
		En: Text{Label: "Error trackers",
			Desc: "Where the guards of new errors read them: an issues API compatible with Sentry, its address, the secret with its token and what to read.", Default: "None"},
		Es: Text{Label: "Gestores de errores",
			Desc: "Donde las guardias de errores nuevos los leen: una API de issues compatible con Sentry, su dirección, el secreto con su token y qué leer.", Default: "Ninguno"}},

	// You.
	{Key: "notify.off", Page: PageNotify,
		En: Text{Label: "Notices turned off", Desc: "The kinds of notice kamar does not send you, of tasks, proposals, conversations, releases and guards.", Default: "None: all on"},
		Es: Text{Label: "Avisos apagados", Desc: "Los tipos de aviso que kamar no te manda, de tareas, propuestas, conversaciones, releases y guardias.", Default: "Ninguno: todos encendidos"}},
	{Key: "notify.summary", Page: PageNotify,
		En: Text{Label: "Daily summary",
			Desc:    "Once a day, at this time in your time zone, the changes that merged on their own and how many things wait for you; off for none. Only when there is something to tell.",
			Default: "At 09:00"},
		Es: Text{Label: "Resumen del día",
			Desc:    "Una vez al día, a esta hora de tu zona horaria, los cambios que entraron solos y cuántas cosas te esperan; off para ninguno. Solo si hay algo que contar.",
			Default: "A las 09:00"}},
	{Key: "notify.release.day", Page: PageNotify,
		En: Text{Label: "Next releases each week", Desc: "The day of the week, or off, kamar tells you what the next release of each repository carries, when it carries something."},
		Es: Text{Label: "Próximas releases cada semana", Desc: "El día de la semana, u off, en que kamar te cuenta lo que lleva la próxima release de cada repositorio, si lleva algo."}},
	{Key: "notify.release.at", Page: PageNotify,
		En: Text{Label: "Time of the weekly release notice", Desc: "The time of that day, in your time zone."},
		Es: Text{Label: "Hora del aviso semanal de releases", Desc: "La hora de ese día, en tu zona horaria."}},
	{Key: "notify.release.pulls", Page: PageNotify,
		En: Text{Label: "Pull requests without deploying", Desc: "Tell once, until the next release, when it carries more pull requests than this. 0 for never."},
		Es: Text{Label: "PRs sin desplegar", Desc: "Avisa una vez, hasta la próxima release, cuando lleva más pull requests que estos. 0 para no avisar."}},
	{Key: "notify.release.days", Page: PageNotify,
		En: Text{Label: "Days without deploying", Unit: "days", Desc: "Tell once, until the next release, when its oldest pull request has waited longer than this. 0 for never."},
		Es: Text{Label: "Días sin desplegar", Unit: "días", Desc: "Avisa una vez, hasta la próxima release, cuando su PR más antiguo lleva más días que estos. 0 para no avisar."}},
	{Key: "notify.contact", Page: PageNotify, Advanced: true,
		En: Text{Label: "Contact for push services",
			Desc:    "Apple, Google and Mozilla ask each server for an email or a website in case its notifications cause trouble. Only they see it.",
			Default: "mailto:push@example.com"},
		Es: Text{Label: "Contacto para los servicios de avisos",
			Desc:    "Apple, Google y Mozilla piden a cada servidor un correo o una web por si sus avisos dan problemas. Solo lo ven ellos.",
			Default: "mailto:push@example.com"}},
	{Key: "strange.language", Page: PageLanguage,
		En: Text{Label: "Language kamar writes in",
			Desc:    "The language of what kamar writes for you: briefs, notes, release pages and summaries, such as English or español.",
			Default: "Your browser's, the first time you open kamar"},
		Es: Text{Label: "Idioma en que escribe kamar",
			Desc:    "El idioma de lo que kamar escribe para ti: resúmenes, notas, páginas de releases y avisos, como español o English.",
			Default: "El de tu navegador, la primera vez que abres kamar"}},
	{Key: "strange.zone", Page: PageLanguage,
		En: Text{Label: "Time zone",
			Desc:    "The time zone of the times you set, such as the summary's, the librarian's or a scheduled task's, such as Europe/Madrid.",
			Default: "Your browser's, the first time you open kamar"},
		Es: Text{Label: "Zona horaria",
			Desc:    "La zona horaria de las horas que pones, como la del resumen, la del bibliotecario o la de una programada, por ejemplo Europe/Madrid.",
			Default: "La de tu navegador, la primera vez que abres kamar"}},
	{Key: "inbox_review.batch", Page: PageInbox,
		En: Text{Label: "Fewest alike things in a batch", Desc: "The review of the Inbox puts this many alike things or more in one decision; below it, each gets its own."},
		Es: Text{Label: "Mínimo de cosas parecidas para un lote", Desc: "El repaso de la Bandeja junta en una decisión estas cosas parecidas o más; por debajo, cada una lleva la suya."}},
	{Key: "inbox_review.small_lines", Page: PageInbox,
		En: Text{Label: "Most lines of a pull request in a batch", Unit: "lines", Desc: "A larger pull request, or one with high risks, gets its own decision."},
		Es: Text{Label: "Máximo de líneas de un PR en un lote", Unit: "líneas", Desc: "Un pull request más grande, o con riesgos altos, lleva su propia decisión."}},
	{Key: "inbox_review.max", Page: PageInbox,
		En: Text{Label: "Most things it reads", Desc: "With more waiting in the Inbox, the rest stay out of the review."},
		Es: Text{Label: "Máximo de cosas que lee", Desc: "Si te esperan más en la Bandeja, las demás se quedan fuera del repaso."}},
	{Key: "inbox_review.notices", Page: PageInbox,
		En: Text{Label: "Most notices it sums up", Desc: "Of the notices you have not read, the newest this many go in the review."},
		Es: Text{Label: "Máximo de avisos que resume", Desc: "De los avisos que no has leído, entran en el repaso estos, los más nuevos."}},
	{Key: "fold_lines", Page: PageLooks, Advanced: true,
		En: Text{Label: "Fold files longer than", Unit: "lines", Desc: "A file whose diff is longer comes folded, behind a button that shows it; 0 folds none."},
		Es: Text{Label: "Plegar ficheros de más de", Unit: "líneas", Desc: "Un fichero cuyo diff es más largo llega plegado, tras un botón que lo enseña; con 0 no se pliega ninguno."}},
	{Key: "generated", Page: PageLooks, Advanced: true,
		En: Text{Label: "Files that come closed",
			Desc:    "The globs of files whose diff comes closed, one per line, such as **/pnpm-lock.yaml: * stays within a folder and ** crosses folders. Empty brings back the list kamar starts with.",
			Default: "Lockfiles, snapshots, minified and built files"},
		Es: Text{Label: "Ficheros que llegan cerrados",
			Desc:    "Los globs de los ficheros cuyo diff llega cerrado, uno por línea, como **/pnpm-lock.yaml: * no sale de una carpeta y ** cruza carpetas. Vacío vuelve a la lista con la que empieza kamar.",
			Default: "Lockfiles, snapshots, ficheros minificados y compilados"}},
	{Key: "live_changes.on", Page: PageLooks, Advanced: true,
		En: Text{Label: "Show live what a running task changes",
			Desc: "The computer that runs a task sends what its files change, and the task's Changes tab updates on its own. Off, the Changes tab does not follow the task while it runs."},
		Es: Text{Label: "Ver en directo lo que cambia una tarea en marcha",
			Desc: "El ordenador que la ejecuta manda lo que cambian sus ficheros, y la pestaña Cambios de la tarea se actualiza sola. Apagado, la pestaña Cambios no sigue a la tarea mientras corre."}},
	{Key: "live_changes.every", Page: PageLooks, Advanced: true,
		En: Text{Label: "Look for live changes every", Unit: "seconds", Desc: "From 2 to 300. Less is fresher and makes git work more on the computer that runs the task."},
		Es: Text{Label: "Mirar los cambios en directo cada", Unit: "segundos", Desc: "De 2 a 300. Menos es más al día y hace trabajar más a git en el ordenador que la ejecuta."}},
	{Key: "live_changes.max_mb", Page: PageLooks, Advanced: true,
		En: Text{Label: "Most live diff to send", Unit: "MB", Desc: "From 1 to 16. Past it, and for binary files, only the file's name and its count of lines go."},
		Es: Text{Label: "Tope de diff en directo", Unit: "MB", Desc: "De 1 a 16. Pasado el tope, y en los ficheros binarios, solo van el nombre del fichero y cuántas líneas cambian."}},
}

// Find is the option of a key.
func Find(key string) (Option, bool) {
	for _, o := range Options {
		if o.Key == key {
			return o, true
		}
	}
	return Option{}, false
}
