// Package words is what the app says by itself, in English and in Spanish: the tray's menu, its dialogs, its
// notifications and the connect page. What ui/src/strings already says goes with the same words.
package words

import "strings"

// Lang is a language the app speaks.
type Lang string

const (
	English Lang = "en"
	Spanish Lang = "es"
)

// Of is the first language of preferred, such as es-ES, that the app speaks, or English.
func Of(preferred []string) Lang {
	for _, p := range preferred {
		language, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(p), "_", "-"), "-")
		switch l := Lang(language); l {
		case English, Spanish:
			return l
		}
	}
	return English
}

// Key is one text of the app.
type Key int

const (
	// The tray's menu.
	OpenApp Key = iota
	NoteIdea
	PauseQueue
	PauseHere
	OpenLetEnd
	HourLetEnd
	TomorrowLetEnd
	OpenStopNow
	HourStopNow
	TomorrowStopNow
	StartHere
	Reload
	ChangeServer
	WithWindows
	Quit

	// Quitting while this computer works.
	QuitOne
	QuitMany
	QuitUnknown
	QuitAloneOne
	QuitAloneMany
	QuitAloneUnknown
	CancelOne
	CancelMany
	QuitAnyway
	Stay

	// Pausing this computer.
	NoWorkHere
	PauseFailed
	StartFailed
	KamarSaid
	KamarLate
	KamarDidNotRun
	Paused
	PausedOpen
	PausedHour
	PausedTomorrow
	LetsEnd
	StopsNow
	Started
	StartedNoRoom
	NoRoomHere

	// The connect page.
	ConnectTitle
	ConnectLead
	ConnectAddress
	Connect
	Connecting
	NotAnAddress
	NoAnswer
	NotKamar
	AppSilent

	count
)

type text struct{ en, es string }

var texts = [count]text{
	OpenApp:         {"Open Kamar", "Abrir Kamar"},
	NoteIdea:        {"Note an idea", "Apuntar una idea"},
	PauseQueue:      {"Pause or resume the queue", "Pausar o reanudar la cola"},
	PauseHere:       {"Pause this computer", "Pausar este ordenador"},
	OpenLetEnd:      {"Until I start it, and let its work end", "Hasta que lo ponga en marcha, y que acabe lo que hace"},
	HourLetEnd:      {"For 1 hour, and let its work end", "Durante 1 hora, y que acabe lo que hace"},
	TomorrowLetEnd:  {"Until tomorrow, and let its work end", "Hasta mañana, y que acabe lo que hace"},
	OpenStopNow:     {"Until I start it, and stop its work now", "Hasta que lo ponga en marcha, y parar ya lo que hace"},
	HourStopNow:     {"For 1 hour, and stop its work now", "Durante 1 hora, y parar ya lo que hace"},
	TomorrowStopNow: {"Until tomorrow, and stop its work now", "Hasta mañana, y parar ya lo que hace"},
	StartHere:       {"Start this computer again", "Poner en marcha este ordenador"},
	Reload:          {"Reload", "Recargar"},
	ChangeServer:    {"Change server", "Cambiar de servidor"},
	WithWindows:     {"Open when Windows starts", "Abrir al iniciar Windows"},
	Quit:            {"Quit Kamar", "Salir de Kamar"},

	QuitOne: {"This computer has a piece of work under way. If you quit, it stops and is cancelled.",
		"Este ordenador tiene un trabajo en marcha. Si sales, se para y queda cancelado."},
	QuitMany: {"This computer has {n} pieces of work under way. If you quit, they stop and are cancelled.",
		"Este ordenador tiene {n} trabajos en marcha. Si sales, se paran y quedan cancelados."},
	QuitUnknown: {"Kamar cannot tell whether this computer has work under way. If you quit, any it has stops and is cancelled.",
		"Kamar no puede saber si este ordenador tiene trabajos en marcha. Si sales, los que tenga se paran y quedan cancelados."},
	QuitAloneOne: {"This computer has a piece of work under way, in a kamar worker that runs without the app. If you quit, it goes on only while WSL is on: Windows turns WSL off soon after its last window closes. The work is then cut, and goes on once WSL is back.",
		"Este ordenador tiene un trabajo en marcha, en un kamar worker que corre sin la app. Si sales, sigue solo mientras WSL esté encendido: Windows lo apaga poco después de cerrar su última ventana. Entonces el trabajo se corta, y sigue cuando WSL vuelve."},
	QuitAloneMany: {"This computer has {n} pieces of work under way, in a kamar worker that runs without the app. If you quit, they go on only while WSL is on: Windows turns WSL off soon after its last window closes. The work is then cut, and goes on once WSL is back.",
		"Este ordenador tiene {n} trabajos en marcha, en un kamar worker que corre sin la app. Si sales, siguen solo mientras WSL esté encendido: Windows lo apaga poco después de cerrar su última ventana. Entonces los trabajos se cortan, y siguen cuando WSL vuelve."},
	QuitAloneUnknown: {"Kamar cannot tell whether this computer has work under way, in a kamar worker that runs without the app. If you quit, any it has goes on only while WSL is on: Windows turns WSL off soon after its last window closes. The work is then cut, and goes on once WSL is back.",
		"Kamar no puede saber si este ordenador tiene trabajos en marcha, en un kamar worker que corre sin la app. Si sales, los que tenga siguen solo mientras WSL esté encendido: Windows lo apaga poco después de cerrar su última ventana. Entonces los trabajos se cortan, y siguen cuando WSL vuelve."},
	CancelOne:  {"Quit and cancel it", "Salir y cancelarlo"},
	CancelMany: {"Quit and cancel them", "Salir y cancelarlos"},
	QuitAnyway: {"Quit anyway", "Salir de todas formas"},
	Stay:       {"Keep Kamar open", "Dejar Kamar abierto"},

	NoWorkHere:  {"This computer does no work for kamar. Turn it on in Settings, Computers.", "Este ordenador no hace trabajos para kamar. Enciéndelo en Ajustes, Ordenadores."},
	PauseFailed: {"This computer could not be paused.", "No se ha podido pausar este ordenador."},
	StartFailed: {"This computer could not be started again.", "No se ha podido poner en marcha este ordenador."},
	KamarSaid:   {"What kamar said:", "Lo que ha dicho kamar:"},
	KamarLate: {"kamar did not answer in time. See in Settings, Computers how it was left.",
		"kamar no ha contestado a tiempo. Mira en Ajustes, Ordenadores cómo ha quedado."},
	KamarDidNotRun: {"kamar could not be run on this computer. The reason is in the app's log, Kamar.log.",
		"No se ha podido ejecutar kamar en este ordenador. El motivo está en el registro de la app, Kamar.log."},
	Paused:         {"{name} is paused", "{name} está en pausa"},
	PausedOpen:     {"Takes nothing until you start it again", "No coge nada hasta que lo pongas en marcha"},
	PausedHour:     {"Takes nothing for 1 hour", "No coge nada durante 1 hora"},
	PausedTomorrow: {"Takes nothing until tomorrow", "No coge nada hasta mañana"},
	LetsEnd:        {"Whatever it is doing goes on until it ends", "Lo que esté haciendo sigue hasta que acabe"},
	StopsNow:       {"Whatever it was doing stops, and later goes on where it was", "Lo que estuviera haciendo se para, y sigue después donde estaba"},
	Started:        {"{name} takes work again", "{name} vuelve a coger trabajos"},
	StartedNoRoom:  {"{name} is no longer paused, but still takes no work", "{name} ya no está en pausa, pero sigue sin coger trabajos"},
	NoRoomHere:     {"Its disk has no room. Free some and it goes on by itself.", "No queda sitio en su disco. Libera sitio y seguirá solo."},

	ConnectTitle: {"Connect to kamar", "Conectar con kamar"},
	ConnectLead: {"Write the address your kamar is at. If it is not running, start it with {command}.",
		"Escribe la dirección en la que está tu kamar. Si no está en marcha, arráncalo con {command}."},
	ConnectAddress: {"Address", "Dirección"},
	Connect:        {"Connect", "Conectar"},
	Connecting:     {"Connecting…", "Conectando…"},
	NotAnAddress:   {"That is not an address. Write it as http://computer:7473", "Eso no es una dirección. Escríbela como http://ordenador:7473"},
	NoAnswer: {"kamar does not answer at {server}. Check that it is running and that the address is right.",
		"kamar no contesta en {server}. Comprueba que está en marcha y que la dirección es esa."},
	NotKamar: {"What answers at {server} is not kamar, or kamar is not well (code {status}). Check the address.",
		"Lo que contesta en {server} no es kamar, o kamar no está bien (código {status}). Comprueba la dirección."},
	AppSilent: {"The app did not answer. Try again.", "La app no ha contestado. Vuelve a intentarlo."},
}

// Say is the text of k in l, with the names in it, such as {name}, changed for what follows each in with.
func (l Lang) Say(k Key, with ...string) string {
	said := texts[k].en
	if l == Spanish {
		said = texts[k].es
	}
	for i := 0; i+1 < len(with); i += 2 {
		said = strings.ReplaceAll(said, "{"+with[i]+"}", with[i+1])
	}
	return said
}
