{{flutter_js}}
{{flutter_build_config}}

// Loads the app, then removes the "Loading TravelBuddy…" screen.
_flutter.loader.load({
  onEntrypointLoaded: async function (engineInitializer) {
    const appRunner = await engineInitializer.initializeEngine();
    const loading = document.getElementById('tb-loading');
    if (loading) loading.remove();
    await appRunner.runApp();
  },
});
