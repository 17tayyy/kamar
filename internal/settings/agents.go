package settings

import (
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// agentTexts are what each agent of kamar.yaml's agents block is called and does, in each language: its name after
// "of" and "del" or "de", and what it does.
var agentTexts = map[string]struct{ en, enDoes, es, esDoes string }{
	config.AgentPlan: {"the planner", "the planner, which prepares the work of an issue before an agent starts",
		"del planificador", "el planificador, que prepara el trabajo de una issue antes de que empiece un agente"},
	config.AgentTask: {"the agent of a piece of work", "the agent of a piece of work, which makes the change in each round",
		"del agente del trabajo", "el agente del trabajo, que hace el cambio en cada ronda"},
	config.AgentTrial: {"the trial in the app", "the agent of a piece of work when it tries its change end to end",
		"de la prueba en la app", "el agente del trabajo cuando prueba su cambio de punta a punta"},
	config.AgentReviewer: {"the reviewer", "the reviewer, which reads each change that passed its checks",
		"del revisor", "el revisor, que lee cada cambio que pasó sus comprobaciones"},
	config.AgentLearn: {"learning", "the agent of a piece of work when it says at the end what it learned and, on a public repository, what its pull request says",
		"de aprender", "el agente del trabajo cuando dice al final lo que aprendió y, en un repositorio público, lo que dice su pull request"},
	config.AgentNotes: {"the reviewer of notes", "the reviewer of the notes a piece of work left",
		"del revisor de notas", "el revisor de las notas que aprendió un trabajo"},
	config.AgentLibrarian: {"the librarian", "the librarian's agents, which keep each shelf of the brain each day",
		"del bibliotecario", "los agentes del bibliotecario, que cuidan cada estante del cerebro cada día"},
	config.AgentFixNotes: {"fixing notes", "the agent that fixes a note of the brain a check found wrong",
		"de arreglar notas", "el agente que arregla una nota del cerebro que una comprobación encontró mal"},
	config.AgentBriefs: {"the briefs of pull requests", "the agent that writes the brief of a pull request",
		"de los resúmenes de PRs", "el agente que escribe el resumen de un pull request"},
	config.AgentStrange: {"kamar's own", "kamar's own agents: the notes of a release and the reading of a new repository",
		"propios de kamar", "los agentes propios de kamar: las notas de una release y la lectura de un repositorio nuevo"},
}

// agentSays are the short phrases of the model and the effort of the agents that are not folded.
var agentSays = map[string]struct{ enModel, enEffort, esModel, esEffort string }{
	config.AgentTask: {"The one that writes the change", "How much it thinks before it writes: more takes more plan",
		"El que escribe el cambio", "Cuánto piensa antes de escribir: más esfuerzo gasta más plan"},
	config.AgentReviewer: {"The one that reads the change once its checks pass", "How closely it reads the change: more takes more plan",
		"El que lee el cambio cuando ha pasado sus comprobaciones", "Con cuánto detalle lee el cambio: más esfuerzo gasta más plan"},
}

// agentOptions are the model and effort of each agent, under Advanced on the factory's page.
func agentOptions() []Option {
	var out []Option
	for _, name := range config.AgentNames {
		txt, def := agentTexts[name], config.DefaultAgentRun(name)
		// Those who write and review the code are at hand, the rest folded.
		says, atHand := agentSays[name]
		folded := !atHand
		out = append(out,
			Option{Key: "agents." + name + ".model", Page: PageFactory, Advanced: true,
				Section: SectionAgents, Folded: folded, Takes: Takes{Kind: KindText, Form: FormModel, Max: config.MaxModel},
				En: Text{Label: "Model of " + txt.en, Says: says.enModel, Default: def.Model,
					Desc: fmt.Sprintf("The Claude model of %s, such as opus, sonnet or %s. kamar passes it to Claude Code on each of its runs.", txt.enDoes, config.DefaultModel)},
				Es: Text{Label: "Modelo " + txt.es, Says: says.esModel, Default: def.Model,
					Desc: fmt.Sprintf("El modelo de Claude con el que corre %s, como opus, sonnet o %s. kamar se lo pasa a Claude Code en cada ejecución.", txt.esDoes, config.DefaultModel)}},
			Option{Key: "agents." + name + ".effort", Page: PageFactory, Advanced: true,
				Section: SectionAgents, Folded: folded, Takes: oneOf(config.Efforts...),
				En: Text{Label: "Effort of " + txt.en, Says: says.enEffort, Default: def.Effort,
					Desc: fmt.Sprintf("The effort of %s, from low to maximum. More effort spends more of the plan on each run.", txt.enDoes)},
				Es: Text{Label: "Esfuerzo " + txt.es, Says: says.esEffort, Default: def.Effort,
					Desc: fmt.Sprintf("El esfuerzo, de bajo a máximo, con el que corre %s. Más esfuerzo gasta más plan en cada ejecución.", txt.esDoes)}})
	}
	outward := strings.Join(config.Outward, ", ")
	names := Takes{Kind: KindList, Max: config.MaxHarness}
	return append(out,
		Option{Key: "agents.harness.user_settings", Page: PageFactory, Advanced: true,
			Section: SectionAgents, Folded: true, Takes: yesNo(),
			En: Text{Label: "Your Claude Code settings in the work", Default: "On",
				Desc: "The agent of a piece of work, its trial and its reviewer load your own Claude Code settings, skills, plugins and hooks besides the repository's, from the folder of the account the work runs with. Your permission rules count too: what they deny stays denied, and so does what they ask about, such as Bash(git commit *) in ask, since nobody is there to answer. When the work runs with another account than your sessions, that folder has its own, and each round warns of it."},
			Es: Text{Label: "Tus ajustes de Claude Code en los trabajos", Default: "Encendido",
				Desc: "El agente de un trabajo, su prueba y su revisor cargan tus propios ajustes, skills, plugins y hooks de Claude Code además de los del repositorio, de la carpeta de la cuenta con la que corren los trabajos. Tus reglas de permisos también cuentan: lo que prohíben sigue prohibido, y también lo que piden confirmar, como Bash(git commit *) en ask, porque no hay nadie para contestar. Si los trabajos corren con otra cuenta que tus sesiones, esa carpeta tiene los suyos, y cada ronda lo avisa."}},
		Option{Key: "agents.harness.user_mcp", Page: PageFactory, Advanced: true,
			Section: SectionAgents, Folded: true, Takes: names,
			En: Text{Label: "Your MCP servers in the work", Default: "None",
				Desc: "Which of your own MCP servers, by name and one per line, the agents of a piece of work get besides the repository's. Only those of your own Claude Code configuration count, the ones claude mcp add --scope user keeps in .claude.json: not those of your plugins nor the connectors of claude.ai. None by default, since the agents read text that others wrote."},
			Es: Text{Label: "Tus servidores MCP en los trabajos", Default: "Ninguno",
				Desc: "Cuáles de tus servidores MCP, por su nombre y uno por línea, tienen los agentes de un trabajo además de los del repositorio. Solo valen los de tu propia configuración de Claude Code, los que claude mcp add --scope user guarda en .claude.json: no los de tus plugins ni los conectores de claude.ai. Ninguno por defecto, porque los agentes leen texto de terceros."}},
		Option{Key: "agents.harness.denied", Page: PageFactory, Advanced: true,
			Section: SectionAgents, Folded: true, Takes: names,
			En: Text{Label: "Tools denied in the work", Default: "None",
				Desc: "More uses of a tool the agents of a piece of work may never make, as Claude Code's permission rules write them and one per line, such as WebFetch. Bash(git push *) and EnterWorktree are always denied, since kamar pushes the branch itself and the work has to stay on it, and so are the tools that take something out or leave work for later (" + outward + ") and any new one of Claude Code's that kamar does not know yet. .claude/ stays closed to them but for its skills. They have the rest of Claude Code's default tools."},
			Es: Text{Label: "Herramientas prohibidas en los trabajos", Default: "Ninguna",
				Desc: "Más usos de una herramienta que los agentes de un trabajo nunca pueden hacer, como los escriben las reglas de permisos de Claude Code y uno por línea, como WebFetch. Bash(git push *) y EnterWorktree están siempre prohibidos, porque kamar empuja la rama él mismo y el trabajo tiene que quedarse en ella, y también las herramientas que sacan algo fuera o dejan trabajo para después (" + outward + ") y cualquier herramienta nueva de Claude Code que kamar aún no conozca. .claude/ les queda cerrada salvo sus skills. Tienen el resto de las herramientas por defecto de Claude Code."}})
}

func init() {
	Options = append(Options, agentOptions()...)
}
