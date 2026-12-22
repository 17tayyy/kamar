package settings

import (
	"fmt"
	"strings"

	"github.com/17tayyy/kamar/internal/config"
)

// agentTexts are what each agent of kamar.yaml's agents block is called and does, in each language: its name after
// "of" and "del" or "de", and what it does.
var agentTexts = map[string]struct{ en, enDoes, es, esDoes string }{
	config.AgentPlan: {"the planner", "the planner, which makes the task of an issue before an agent starts",
		"del planificador", "el planificador, que hace la tarea de una issue antes de que empiece un agente"},
	config.AgentTask: {"the agent of a task", "the agent of a task, which makes the change in each round",
		"del agente de la tarea", "el agente de la tarea, que hace el cambio en cada ronda"},
	config.AgentTrial: {"the trial in the app", "the agent of a task when it tries its change end to end",
		"de la prueba en la app", "el agente de la tarea cuando prueba su cambio de punta a punta"},
	config.AgentReviewer: {"the reviewer", "the reviewer, which reads each change that passed its checks",
		"del revisor", "el revisor, que lee cada cambio que pasó sus checks"},
	config.AgentLearn: {"learning", "the agent of a task when it says at the end what it learned and, on a public repository, what its pull request says",
		"de aprender", "el agente de la tarea cuando dice al final lo que aprendió y, en un repositorio público, lo que dice su pull request"},
	config.AgentNotes: {"the reviewer of notes", "the reviewer of the notes a task learned",
		"del revisor de notas", "el revisor de las notas que aprendió una tarea"},
	config.AgentLibrarian: {"the librarian", "the librarian's agents, which keep each shelf of the brain each day",
		"del bibliotecario", "los agentes del bibliotecario, que cuidan cada estante del cerebro cada día"},
	config.AgentFixNotes: {"fixing notes", "the agent that fixes a note of the brain a check found wrong",
		"de arreglar notas", "el agente que arregla una nota del cerebro que una comprobación encontró mal"},
	config.AgentBriefs: {"the briefs of pull requests", "the agent that writes the brief of a pull request",
		"de los resúmenes de PRs", "el agente que escribe el resumen de un pull request"},
	config.AgentStrange: {"Strange", "Strange's own agents: the review of the inbox, the notes of a release and the reading of a new repository",
		"de Strange", "los agentes propios de Strange: el repaso de la Bandeja, las notas de una release y la lectura de un repositorio nuevo"},
}

// agentOptions are the model and effort of each agent, under Advanced on the factory's page.
func agentOptions() []Option {
	var out []Option
	for _, name := range config.AgentNames {
		txt, def := agentTexts[name], config.DefaultAgentRun(name)
		out = append(out,
			Option{Key: "agents." + name + ".model", Page: PageFactory, Advanced: true,
				En: Text{Label: "Model of " + txt.en, Default: def.Model,
					Desc: fmt.Sprintf("The Claude model of %s, such as opus, sonnet or %s. kamar passes it to Claude Code on each of its runs.", txt.enDoes, config.DefaultModel)},
				Es: Text{Label: "Modelo " + txt.es, Default: def.Model,
					Desc: fmt.Sprintf("El modelo de Claude con el que corre %s, como opus, sonnet o %s. kamar se lo pasa a Claude Code en cada ejecución.", txt.esDoes, config.DefaultModel)}},
			Option{Key: "agents." + name + ".effort", Page: PageFactory, Advanced: true,
				En: Text{Label: "Effort of " + txt.en, Default: def.Effort,
					Desc: fmt.Sprintf("The effort of %s, from low to max. More effort spends more of the plan on each run.", txt.enDoes)},
				Es: Text{Label: "Esfuerzo " + txt.es, Default: def.Effort,
					Desc: fmt.Sprintf("El esfuerzo, de low a max, con el que corre %s. Más esfuerzo gasta más plan en cada ejecución.", txt.esDoes)}})
	}
	out = append(out,
		Option{Key: "agents.harness.user_settings", Page: PageFactory, Advanced: true,
			En: Text{Label: "Your Claude Code settings in tasks", Default: "On",
				Desc: "The agents of a task, its trial and its reviewer load your own Claude Code settings, with your skills, plugins and hooks, besides the repository's. Your permission rules count too: what they deny stays denied, and so does what they ask about, such as Bash(git commit *) in ask, since nobody is there to answer."},
			Es: Text{Label: "Tus ajustes de Claude Code en las tareas", Default: "Encendido",
				Desc: "Los agentes de una tarea, su prueba y su revisor cargan tus propios ajustes de Claude Code, con tus skills, plugins y hooks, además de los del repositorio. Tus reglas de permisos también cuentan: lo que prohíben sigue prohibido, y también lo que piden confirmar, como Bash(git commit *) en ask, porque no hay nadie para contestar."}},
		Option{Key: "agents.harness.user_mcp", Page: PageFactory, Advanced: true,
			En: Text{Label: "Your MCP servers in tasks", Default: "None",
				Desc: "Which of your own MCP servers, by name and separated by commas, the agents of a task get besides the repository's. Only those of your own Claude Code configuration count, the ones claude mcp add --scope user keeps in .claude.json: not those of your plugins nor the connectors of claude.ai. None by default, since tasks read text that others wrote."},
			Es: Text{Label: "Tus servidores MCP en las tareas", Default: "Ninguno",
				Desc: "Cuáles de tus servidores MCP, por su nombre y separados por comas, tienen los agentes de una tarea además de los del repositorio. Solo valen los de tu propia configuración de Claude Code, los que claude mcp add --scope user guarda en .claude.json: no los de tus plugins ni los conectores de claude.ai. Ninguno por defecto, porque las tareas leen texto de terceros."}},
		Option{Key: "agents.harness.denied", Page: PageFactory, Advanced: true,
			En: Text{Label: "Tools denied to tasks", Default: "None",
				Desc: "More uses of a tool the agents of a task may never make, as Claude Code's permission rules write them and separated by commas, such as WebFetch. " + strings.Join(config.DefaultDenied, " and ") + " are always denied, since kamar pushes the branch itself and the work has to stay on it, and .claude/ stays closed to them but for its skills; they have every other tool of Claude Code."},
			Es: Text{Label: "Herramientas prohibidas en las tareas", Default: "Ninguna",
				Desc: "Más usos de una herramienta que los agentes de una tarea nunca pueden hacer, como los escriben las reglas de permisos de Claude Code y separados por comas, como WebFetch. " + strings.Join(config.DefaultDenied, " y ") + " están siempre prohibidos, porque kamar empuja la rama él mismo y el trabajo tiene que quedarse en ella, y .claude/ les queda cerrada salvo sus skills; tienen todas las demás herramientas de Claude Code."}})
	return out
}

func init() {
	Options = append(Options, agentOptions()...)
}
