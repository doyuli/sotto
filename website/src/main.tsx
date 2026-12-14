import { hydrate, render } from "@solidjs/web";
import App from "./App";
import "./styles/global.css";

const root = document.getElementById("root")!;
if (import.meta.env.DEV) render(() => <App />, root);
else hydrate(() => <App />, root);
