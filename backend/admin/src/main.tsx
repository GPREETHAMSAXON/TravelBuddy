import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { loadConfig } from "./api/client";
import { App } from "./App";
import "./styles.css";

const root = createRoot(document.getElementById("root")!);
loadConfig()
  .then(() =>
    root.render(
      <StrictMode>
        <App />
      </StrictMode>,
    ),
  )
  .catch((e) => root.render(<p className="error">Could not load config.json: {String(e)}</p>));
