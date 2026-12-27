import autoprefixer from "autoprefixer";
import tailwindcss from "tailwindcss";

// The panel injects the same stylesheet inside its own shadow root.
export default { plugins: [tailwindcss(), autoprefixer()] };
