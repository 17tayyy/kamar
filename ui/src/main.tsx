import { createRoot } from "react-dom/client";
import { App } from "./App";
import "./index.css";
import { followNotifications } from "./notifications";
import { reloadOnMissingFiles } from "./version";

followNotifications();
reloadOnMissingFiles();
const draw = () => createRoot(document.getElementById("root")!).render(<App />);
// The typeface is asked for before there is text: were it to come after, its other widths would move what is drawn. A
// browser that has it already waits nothing, and one that takes long goes on without it.
const typeface = document.fonts?.load('1em "Inter Variable"');
void Promise.race([typeface, new Promise((done) => setTimeout(done, 400))]).then(draw, draw);
