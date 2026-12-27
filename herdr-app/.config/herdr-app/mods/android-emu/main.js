// android-emu: palette actions only (see mod.json). This view shows nothing.
// herdr-app needs a main.js with a view class in every mod folder.
import { View, div } from "gpui-kit";

export default class AndroidEmu extends View {
  render(_cx) {
    return div().id("android-emu");
  }
}
