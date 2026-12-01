// Entry for `node --test <this folder>/`: Node 22 loads a folder argument as a module.
const { readdirSync } = require("node:fs");

for (const name of readdirSync(__dirname).sort()) {
  if (name.endsWith(".test.mjs")) import("./" + name);
}
