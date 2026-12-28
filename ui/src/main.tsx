import { createRoot } from "react-dom/client";
import { App } from "./App";
import "./index.css";
import { followNotifications } from "./notifications";
import { typefaceReady } from "./typeface";
import { followWorker } from "./serviceWorker";
import { catchUpBuild, reloadOnMissingFiles, tidyAddress } from "./version";

tidyAddress();
followNotifications();
followWorker(catchUpBuild);
reloadOnMissingFiles();
void typefaceReady().then(() => createRoot(document.getElementById("root")!).render(<App />));
