import { render } from "@solidjs/web";
import AuthGate from "./AuthGate";
import "./styles.css";

const root = document.getElementById("root");
if (!root) throw new Error("Missing #root element");

render(() => <AuthGate />, root);
