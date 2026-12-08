App({
  onLaunch() {
    const settings = wx.getStorageSync("gamelib_settings");
    if (!settings) {
      wx.setStorageSync("gamelib_settings", {
        baseUrl: "http://localhost:8080",
        apiKey: "",
        selectedKnowledgeBaseId: "",
        locale: "zh"
      });
    }
  }
});
