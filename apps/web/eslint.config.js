import js from "@eslint/js";
import globals from "globals";
import tseslint from "typescript-eslint";
import reactHooks from "eslint-plugin-react-hooks";
import boundaries from "eslint-plugin-boundaries";

export default tseslint.config(
  {
    ignores: ["dist/**", "src/api/schema.d.ts", "eslint.config.js", "vite.config.ts"],
  },
  js.configs.recommended,
  ...tseslint.configs.strictTypeChecked,
  {
    languageOptions: {
      globals: globals.browser,
      parserOptions: {
        projectService: true,
        tsconfigRootDir: import.meta.dirname,
      },
    },
    linterOptions: {
      noInlineConfig: true,
      reportUnusedDisableDirectives: "error",
    },
    plugins: {
      "react-hooks": reactHooks,
      boundaries,
    },
    settings: {
      "boundaries/elements": [
        { type: "app", pattern: "src/app" },
        { type: "features", pattern: "src/features/*" },
        { type: "shared", pattern: "src/shared" },
        { type: "api", pattern: "src/api" },
      ],
      "boundaries/ignore": ["src/main.tsx"],
    },
    rules: {
      ...reactHooks.configs.recommended.rules,
      "@typescript-eslint/no-explicit-any": "error",
      "boundaries/dependencies": [
        "error",
        {
          default: "disallow",
          message:
            "Architecture boundary violation: check eslint.config.js. Move shared code to src/shared/ instead of importing across forbidden layers.",
          policies: [
            {
              from: { element: { type: "shared" } },
              allow: { to: { element: { type: "shared" } } },
              message:
                "src/shared/ may only import from src/shared/. Move app or feature logic out of shared.",
            },
            {
              from: { element: { type: "api" } },
              allow: { to: { element: { type: "api" } } },
              message:
                "src/api/ may only import from src/api/. Keep generated contracts and client transport pure.",
            },
            {
              from: { element: { type: "features" } },
              allow: { to: { element: { types: ["shared", "api"] } } },
              message:
                "Cross-feature import is forbidden. Move shared code to src/shared/ instead of importing another feature.",
            },
            {
              from: { element: { type: "app" } },
              allow: {
                to: { element: { types: ["app", "features", "shared", "api"] } },
              },
            },
          ],
        },
      ],
    },
  },
);
