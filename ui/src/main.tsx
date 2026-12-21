import { createRoot } from "react-dom/client";
import { App } from "./App";
import "./index.css";
import { followNotifications } from "./notifications";
import { reloadOnMissingFiles } from "./version";

followNotifications();
reloadOnMissingFiles();
createRoot(document.getElementById("root")!).render(<App />);
