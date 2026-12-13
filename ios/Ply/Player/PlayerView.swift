#if os(iOS)
import AVKit
import MediaPlayer
import SwiftUI

/// Frames of the player's controls, for the layout tests.
nonisolated struct PlayerLayoutFramesKey: PreferenceKey {
    static let defaultValue: [String: CGRect] = [:]
    static func reduce(value: inout [String: CGRect], nextValue: () -> [String: CGRect]) {
        value.merge(nextValue(), uniquingKeysWith: { _, new in new })
    }
}

extension View {
    func playerFrame(_ id: String) -> some View {
        background(GeometryReader { geo in
            Color.clear.preference(key: PlayerLayoutFramesKey.self, value: [id: geo.frame(in: .global)])
        })
    }
}

/// Picture in Picture for the player's layer, and whether it can start now (the button is off until it can).
@Observable final class PlayerPictureInPicture {
    private(set) var isPossible = false
    private(set) var isActive = false
    @ObservationIgnored private(set) var controller: AVPictureInPictureController?
    @ObservationIgnored private var observations: [NSKeyValueObservation] = []

    func attach(_ layer: AVPlayerLayer, delegate: AVPictureInPictureControllerDelegate) {
        guard AVPictureInPictureController.isPictureInPictureSupported(),
              let controller = AVPictureInPictureController(playerLayer: layer) else { return }
        controller.delegate = delegate
        // The app going to the background while it plays takes it into PiP, as AVKit's player did.
        controller.canStartPictureInPictureAutomaticallyFromInline = true
        self.controller = controller
        observations = [
            controller.observe(\.isPictureInPicturePossible, options: [.initial, .new]) { [weak self] c, _ in
                let possible = c.isPictureInPicturePossible
                Task { @MainActor in self?.isPossible = possible }
            },
            controller.observe(\.isPictureInPictureActive, options: [.initial, .new]) { [weak self] c, _ in
                let active = c.isPictureInPictureActive
                Task { @MainActor in self?.isActive = active }
            },
        ]
    }

    func toggle() {
        guard let controller else { return }
        if controller.isPictureInPictureActive {
            controller.stopPictureInPicture()
        } else {
            controller.startPictureInPicture()
        }
    }

    func detach() {
        observations = []
        controller?.delegate = nil
        controller = nil
    }
}

/// ply's own controls over the picture (docs/M11-CLIENTS.md, "The player"): close, Picture in Picture and
/// AirPlay on top; back, play/pause and forward in the middle; the title, speed, tracks and mute over the
/// timeline at the foot. While the play is on a TV, the remote takes the picture's place.
struct PlayerControls: View {
    let transport: PlayerTransport
    let chrome: PlayerChrome
    let pictureInPicture: PlayerPictureInPicture
    var onClose: () -> Void
    /// The remote's chevron: the player steps aside for the mini-player.
    var onCollapse: () -> Void = {}
    /// A pinch: true fills the screen, false fits the whole picture.
    var onFill: (Bool) -> Void

    var body: some View {
        if transport.isExternal {
            PlayerRemoteView(transport: transport, onCollapse: onCollapse, onStop: onClose)
        } else {
            ZStack {
                gestureSurface
                SubtitleOverlay(playback: transport.playback,
                                lift: chrome.visible ? PlyDesign.playerSubtitleLiftWithControls : PlyDesign.playerSubtitleLift)
                    .animation(.easeInOut(duration: 0.25), value: chrome.visible)
                controls
                    .opacity(chrome.visible ? 1 : 0)
                    .allowsHitTesting(chrome.visible)
                    .accessibilityHidden(!chrome.visible)
            }
        }
    }

    /// The picture itself: a tap shows or hides the controls, a pinch fills or fits, a swipe down closes.
    private var gestureSurface: some View {
        Color.clear
            .contentShape(Rectangle())
            .onTapGesture { chrome.toggle() }
            .gesture(MagnifyGesture().onEnded { onFill($0.magnification > 1) })
            .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { drag in
                let down = drag.translation.height
                if down > PlyDesign.playerSwipeToClose, abs(drag.translation.width) < down { onClose() }
            })
            .accessibilityHidden(true)
    }

    private var controls: some View {
        VStack(spacing: 0) {
            HStack(spacing: PlyDesign.glassCircleGroupSpacing) {
                GlassCloseButton(action: onClose)
                    .playerFrame("close")
                Spacer(minLength: 0)
                Button { pictureInPicture.toggle() } label: {
                    GlassCircleIconLabel(systemImage: pictureInPicture.isActive ? "pip.exit" : "pip.enter")
                }
                .buttonStyle(.plain)
                .disabled(!pictureInPicture.isPossible)
                .accessibilityLabel("Picture in Picture")
                .playerFrame("pip")
                PlayerRouteButton(active: transport.isExternal)
                    .playerFrame("airplay")
            }
            Spacer(minLength: 0)
            PlayerTransportButtons(transport: transport)
            Spacer(minLength: 0)
            VStack(spacing: PlyDesign.sectionHeaderSpacing) {
                HStack(spacing: PlyDesign.glassCircleGroupSpacing) {
                    Text(transport.title)
                        .font(.headline)
                        .foregroundStyle(.white)
                        .lineLimit(1)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .shadow(color: .black.opacity(0.4), radius: 3, y: 1)
                        .playerFrame("title")
                    PlayerSpeedMenu(transport: transport)
                        .playerFrame("speed")
                    PlayerTrackMenu(playback: transport.playback)
                        .playerFrame("tracks")
                    Button { transport.toggleMute() } label: {
                        GlassCircleIconLabel(systemImage: transport.isMuted ? "speaker.slash.fill" : "speaker.wave.2.fill")
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(transport.isMuted ? "Unmute" : "Mute")
                    .playerFrame("mute")
                }
                PlayerTimeline(transport: transport, onScrubbing: { chrome.holding = $0 })
                    .playerFrame("timeline")
            }
        }
        .padding(.horizontal, PlyDesign.contentHorizontalPadding)
        .padding(.vertical, PlyDesign.overlayTopOffset)
        .background { scrims }
        .simultaneousGesture(TapGesture().onEnded { chrome.wake() })
    }

    /// Dark gradients at the top and the foot, so the white controls read over a bright picture.
    private var scrims: some View {
        VStack(spacing: 0) {
            LinearGradient(colors: [.black.opacity(PlyDesign.playerScrimOpacity), .clear], startPoint: .top, endPoint: .bottom)
                .frame(height: PlyDesign.playerScrimHeight)
            Spacer(minLength: 0)
            LinearGradient(colors: [.clear, .black.opacity(PlyDesign.playerScrimOpacity)], startPoint: .top, endPoint: .bottom)
                .frame(height: PlyDesign.playerScrimHeight)
        }
        .ignoresSafeArea()
        .allowsHitTesting(false)
    }
}

/// Back 10 s, play/pause, forward 10 s: the player's middle and the remote's.
struct PlayerTransportButtons: View {
    let transport: any RemoteTransport

    var body: some View {
        HStack(spacing: PlyDesign.playerTransportSpacing) {
            Button { transport.skip(by: -PlayerTransport.skipInterval) } label: {
                GlassCircleIconLabel(systemImage: "gobackward.10", size: PlyDesign.playerSkipSize)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Back 10 seconds")
            .playerFrame("back")
            Button { transport.togglePlay() } label: {
                GlassCircleIconLabel(systemImage: transport.isPlaying ? "pause.fill" : "play.fill",
                                     size: PlyDesign.heroPlaySize, glyphSize: PlyDesign.heroPlayGlyphSize)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(transport.isPlaying ? "Pause" : "Play")
            .playerFrame("playPause")
            Button { transport.skip(by: PlayerTransport.skipInterval) } label: {
                GlassCircleIconLabel(systemImage: "goforward.10", size: PlyDesign.playerSkipSize)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Forward 10 seconds")
            .playerFrame("forward")
        }
    }
}

/// The timeline: a glass capsule with the time played, the bar, and the time left. A finger anywhere on
/// the bar drags the position, and the play seeks there when it lets go. A drag the system cancels (an edge
/// swipe, a call) lets go without a seek. Until the play's length is known, the bar does nothing.
struct PlayerTimeline: View {
    let transport: any RemoteTransport
    var onScrubbing: (Bool) -> Void = { _ in }
    /// True while a finger is on the bar; SwiftUI resets it however the drag ends, cancelled included.
    @GestureState private var dragging = false

    var body: some View {
        let duration = transport.duration
        let position = transport.shownPosition
        let fraction = duration > 0 ? min(1, max(0, position / duration)) : 0
        let trackHeight: CGFloat = dragging ? 8 : 6
        let thumbSize: CGFloat = dragging ? 16 : 12
        HStack(spacing: PlyDesign.capsuleHorizontalPadding) {
            Text(Format.clock(position))
                .playerFrame("elapsed")
            GeometryReader { geo in
                ZStack(alignment: .leading) {
                    Capsule()
                        .fill(.white.opacity(0.28))
                        .frame(height: trackHeight)
                    Capsule()
                        .fill(Color.plyAccent)
                        .frame(width: max(duration > 0 ? trackHeight : 0, geo.size.width * fraction), height: trackHeight)
                    if duration > 0 {
                        Circle()
                            .fill(.white)
                            .frame(width: thumbSize, height: thumbSize)
                            .shadow(color: .black.opacity(0.35), radius: 3, y: 1)
                            .offset(x: max(0, min(geo.size.width - thumbSize, geo.size.width * fraction - thumbSize / 2)))
                    }
                }
                .frame(maxHeight: .infinity)
                .animation(.snappy(duration: 0.15), value: dragging)
                .contentShape(Rectangle())
                .gesture(DragGesture(minimumDistance: 0)
                    .updating($dragging) { _, state, _ in state = true }
                    .onChanged { drag in
                        guard duration > 0 else { return }
                        onScrubbing(true)
                        transport.scrub(to: seconds(at: drag.location.x, width: geo.size.width, duration: duration))
                    }
                    .onEnded { drag in
                        guard duration > 0 else { return }
                        transport.seek(to: seconds(at: drag.location.x, width: geo.size.width, duration: duration))
                    })
            }
            .onChange(of: dragging) { _, now in
                guard !now else { return }
                // After a seek this finds nothing left to clear; after a cancel it is what lets go.
                transport.scrub(to: nil)
                onScrubbing(false)
            }
            Text("-\(Format.clock(max(0, duration - position)))")
                .playerFrame("remaining")
        }
        .font(.caption.weight(.semibold))
        .monospacedDigit()
        .foregroundStyle(.white)
        .padding(.horizontal, PlyDesign.capsuleHorizontalPadding + PlyDesign.capsuleVerticalPadding)
        .frame(height: PlyDesign.iconButtonSize)
        .plyGlassCapsule(tintOpacity: PlyDesign.glassCircleTintOpacity)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Timeline")
        .accessibilityValue("\(Format.clock(position)) of \(Format.clock(duration))")
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: transport.skip(by: PlayerTransport.skipInterval)
            case .decrement: transport.skip(by: -PlayerTransport.skipInterval)
            @unknown default: break
            }
        }
    }

    private func seconds(at x: CGFloat, width: CGFloat, duration: Double) -> Double {
        guard width > 0 else { return 0 }
        return Double(min(1, max(0, x / width))) * duration
    }
}

/// The speed, shown as "1×" in a glass circle; the menu picks 0.5× to 2×.
struct PlayerSpeedMenu: View {
    let transport: any RemoteTransport

    var body: some View {
        Menu {
            Picker("Speed", selection: Binding(get: { transport.speed }, set: { transport.setSpeed($0) })) {
                ForEach(PlayerTransport.speeds, id: \.self) { speed in
                    Text(PlayerTransport.speedLabel(speed)).tag(speed)
                }
            }
        } label: {
            GlassCircle(selected: transport.speed != 1) {
                Text(PlayerTransport.speedLabel(transport.speed))
                    .font(.system(size: PlyDesign.iconButtonGlyphSize - 4, weight: .bold))
                    .foregroundStyle(transport.speed != 1 ? .black : .white)
                    .minimumScaleFactor(0.7)
            }
        }
        .accessibilityLabel("Speed")
        .accessibilityValue(PlayerTransport.speedLabel(transport.speed))
    }
}

/// Audio and subtitles in one menu, two sections; the bubble fills in the accent while subtitles are on.
struct PlayerTrackMenu: View {
    let playback: PlaybackController

    var body: some View {
        let subtitlesOn = playback.selectedSubtitle != nil
        Menu {
            Section("Audio") {
                if playback.availableAudioStreams.isEmpty {
                    Text("Default Audio")
                }
                ForEach(playback.availableAudioStreams, id: \.index) { stream in
                    check(stream.label, on: playback.activeAudioIndex == stream.index) {
                        await playback.selectAudio(stream.index)
                    }
                }
            }
            Section("Subtitles") {
                check("Off", on: !subtitlesOn) { await playback.selectSubtitle(nil) }
                ForEach(playback.availableSubtitles, id: \.0.key) { sub, choice in
                    check(sub.image ? "\(sub.label) (burned in)" : sub.label, on: playback.selectedSubtitle == choice) {
                        await playback.selectSubtitle(choice)
                    }
                }
            }
        } label: {
            GlassCircleIconLabel(systemImage: subtitlesOn ? "captions.bubble.fill" : "captions.bubble",
                                 color: subtitlesOn ? .plyAccent : .white)
        }
        .accessibilityLabel("Audio and Subtitles")
    }

    private func check(_ title: String, on: Bool, _ action: @escaping () async -> Void) -> some View {
        Button {
            Task { await action() }
        } label: {
            if on { Label(title, systemImage: "checkmark") } else { Text(title) }
        }
    }
}

/// AirPlay: the system's route picker, under the same glass circle as the other controls (its own glyph is
/// hidden, so the circle's shows). Filled in the accent while the play is on a TV.
struct PlayerRouteButton: View {
    var active: Bool

    var body: some View {
        GlassCircleIconLabel(systemImage: "airplayvideo", selected: active)
            .accessibilityHidden(true)
            .overlay { RoutePicker() }
    }

    private struct RoutePicker: UIViewRepresentable {
        func makeUIView(context: Context) -> AVRoutePickerView {
            let picker = AVRoutePickerView()
            picker.prioritizesVideoDevices = true
            picker.tintColor = .clear
            picker.activeTintColor = .clear
            picker.accessibilityLabel = String(localized: "AirPlay")
            return picker
        }

        func updateUIView(_ uiView: AVRoutePickerView, context: Context) {}
    }
}

/// The TV's volume (the system's own slider, which drives an AirPlay route's volume), styled with a
/// restrained white track and centered circular thumb so it never competes with the amber timeline.
struct PlayerVolumeSlider: UIViewRepresentable {
    func makeUIView(context: Context) -> MPVolumeView {
        let view = CenteredVolumeView()
        view.setMinimumVolumeSliderImage(Self.trackImage(color: .white.withAlphaComponent(0.88)), for: .normal)
        view.setMaximumVolumeSliderImage(Self.trackImage(color: .white.withAlphaComponent(0.22)), for: .normal)
        view.setVolumeThumbImage(Self.thumbImage, for: .normal)
        return view
    }

    func updateUIView(_ uiView: MPVolumeView, context: Context) {}

    private static func trackImage(color: UIColor) -> UIImage {
        let size = CGSize(width: 8, height: 4)
        let image = UIGraphicsImageRenderer(size: size).image { ctx in
            color.setFill()
            UIBezierPath(roundedRect: CGRect(origin: .zero, size: size), cornerRadius: 2).fill()
        }
        return image.resizableImage(withCapInsets: UIEdgeInsets(top: 0, left: 2, bottom: 0, right: 2))
    }

    private static let thumbImage: UIImage = {
        let size = CGSize(width: 14, height: 14)
        return UIGraphicsImageRenderer(size: size).image { _ in
            UIColor.white.setFill()
            UIBezierPath(ovalIn: CGRect(origin: .zero, size: size)).fill()
        }
    }()

    private final class CenteredVolumeView: MPVolumeView {
        override func layoutSubviews() {
            super.layoutSubviews()
            for subview in subviews where subview is UISlider {
                subview.center = CGPoint(x: subview.center.x, y: bounds.midY)
            }
        }
    }
}

/// Dedicated TV volume bar: speaker icons flanking `PlayerVolumeSlider` inside a glass capsule.
struct PlayerVolumeBar: View {
    var body: some View {
        HStack(spacing: PlyDesign.capsuleHorizontalPadding) {
            Image(systemName: "speaker.fill")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.white.opacity(0.65))
                .accessibilityHidden(true)
            PlayerVolumeSlider()
                .frame(height: 28)
            Image(systemName: "speaker.wave.3.fill")
                .font(.caption.weight(.semibold))
                .foregroundStyle(.white.opacity(0.65))
                .accessibilityHidden(true)
        }
        .padding(.horizontal, PlyDesign.capsuleHorizontalPadding + PlyDesign.capsuleVerticalPadding)
        .frame(height: PlyDesign.iconButtonSize)
        .plyGlassCapsule(tintOpacity: PlyDesign.glassCircleTintOpacity)
        .accessibilityLabel("TV Volume")
    }
}

/// The remote, in place of the picture while the play is on a TV (docs/M11-CLIENTS.md, "The remote"): the
/// poster over its own colours, where it plays, the title and facts, the timeline and transport, then
/// speed, tracks, the TV's volume and Stop.
struct PlayerRemoteView: View {
    let transport: any RemoteTransport
    /// The chevron: the remote steps aside for the mini-player while the TV plays on.
    var onCollapse: () -> Void
    var onStop: () -> Void
    @State private var poster: UIImage?
    @State private var palette: PosterPalette = .fallback

    private var playback: PlaybackController { transport.playback }

    /// A film's name (an extra's own name), or a series' name and the episode's code: the remote's title,
    /// and the mini-player's.
    static func headline(_ item: Item) -> String {
        item.isEpisode ? Format.facts(item.show, item.episodeCode) : item.playerTitle
    }

    /// "Playing on Living Room", or "Playing on TV" while AirPlay has not named it.
    static func whereItPlays(_ routeName: String?) -> Text {
        if let routeName { Text("Playing on \(routeName)") } else { Text("Playing on TV") }
    }

    var body: some View {
        let item = playback.itemDetail?.item
        ZStack {
            LivingMeshBackdrop(palette: palette)
                .ignoresSafeArea()
            VStack(spacing: PlyDesign.detailSectionSpacing) {
                HStack(spacing: PlyDesign.glassCircleGroupSpacing) {
                    GlassIconButton(systemImage: "chevron.down", accessibilityLabel: "Hide remote", action: onCollapse)
                        .playerFrame("remoteCollapse")
                    Label {
                        Self.whereItPlays(transport.routeName)
                    } icon: {
                        Image(systemName: "tv")
                    }
                    .plyMicroSpecsStyle()
                    .lineLimit(1)
                    .frame(maxWidth: .infinity, alignment: .center)
                    .playerFrame("remoteRoute")
                    PlayerRouteButton(active: true)
                        .playerFrame("remoteAirplay")
                }
                Spacer(minLength: 0)
                Group {
                    if let poster {
                        Image(uiImage: poster).resizable().scaledToFit()
                    } else {
                        Rectangle().fill(.quaternary).aspectRatio(2.0 / 3.0, contentMode: .fit)
                    }
                }
                .clipShape(.rect(cornerRadius: PlyDesign.panelCornerRadius))
                .shadow(color: .black.opacity(0.4), radius: 20, y: 10)
                .frame(minHeight: 100, maxHeight: .infinity)
                .accessibilityHidden(true)
                .playerFrame("remotePoster")
                VStack(spacing: PlyDesign.resultRowSpacing) {
                    Text(item.map(Self.headline) ?? "")
                        .plyHeroTitleStyle(size: 24)
                        .multilineTextAlignment(.center)
                    if let item {
                        // An extra has no year of its own: the owner's is not it (docs/M14-EXTRAS.md).
                        let facts = item.isEpisode ? (item.episodeTitle ?? item.title)
                            : (item.isExtra ? nil : item.year.map(String.init))
                        Text(Format.facts(facts, item.durationSec > 0 ? Format.runtime(item.durationSec) : nil))
                            .plyMicroSpecsStyle()
                            .textCase(.uppercase)
                    }
                }
                .playerFrame("remoteTitle")
                PlayerTimeline(transport: transport)
                    .playerFrame("remoteTimeline")
                PlayerTransportButtons(transport: transport)
                PlayerVolumeBar()
                    .playerFrame("remoteVolume")
                HStack(spacing: PlyDesign.remoteUtilitySpacing) {
                    PlayerSpeedMenu(transport: transport)
                        .playerFrame("remoteSpeed")
                    PlayerTrackMenu(playback: playback)
                        .playerFrame("remoteTracks")
                    GlassIconButton(systemImage: "stop.fill", accessibilityLabel: "Stop", action: onStop)
                        .playerFrame("remoteStop")
                }
            }
            .padding(.horizontal, PlyDesign.contentHorizontalPadding)
            .padding(.vertical, PlyDesign.overlayTopOffset)
        }
        .task(id: item?.poster) {
            guard let url = playback.imageURL(item?.poster) else { return }
            async let image = ImagePipeline.shared.image(for: url)
            async let colours = PosterPaletteExtractor.shared.palette(for: url)
            let (loaded, extracted) = await (image, colours)
            guard !Task.isCancelled else { return }
            poster = loaded
            palette = extracted
        }
    }
}

/// The play on a TV while its remote is hidden (docs/M11-CLIENTS.md, "The mini-player"), in the tab
/// bar's accessory: the poster, the title and where it plays; a tap brings the remote back, and the
/// button plays or pauses.
struct MiniPlayer: View {
    let remote: any RemoteTransport
    var onExpand: () -> Void
    @Environment(\.tabViewBottomAccessoryPlacement) private var placement

    var body: some View {
        let item = remote.playback.itemDetail?.item
        let title = item.map(PlayerRemoteView.headline) ?? ""
        HStack(spacing: PlyDesign.sectionHeaderSpacing) {
            Button(action: onExpand) {
                HStack(spacing: PlyDesign.sectionHeaderSpacing) {
                    RemoteImage(path: item?.poster, placeholder: "film")
                        .frame(width: PlyDesign.miniPlayerPosterHeight * 2 / 3, height: PlyDesign.miniPlayerPosterHeight)
                        .clipShape(.rect(cornerRadius: BrowseRow.posterCornerRadius))
                        .playerFrame("miniPoster")
                    VStack(alignment: .leading, spacing: 0) {
                        Text(title)
                            .font(.subheadline.weight(.semibold))
                            .lineLimit(1)
                        // The bar's inline accessory, minimised beside the tabs, has room for one line.
                        if placement != .inline {
                            PlayerRemoteView.whereItPlays(remote.routeName)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .playerFrame("miniTitle")
                }
                .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityElement(children: .combine)
            .accessibilityHint("Shows the remote")
            Button { remote.togglePlay() } label: {
                Image(systemName: remote.isPlaying ? "pause.fill" : "play.fill")
                    .font(.system(size: PlyDesign.iconButtonGlyphSize, weight: .semibold))
                    .frame(width: PlyDesign.iconButtonSize, height: PlyDesign.iconButtonSize)
                    .contentShape(.rect)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(remote.isPlaying ? "Pause" : "Play")
            .playerFrame("miniPlayPause")
        }
        .padding(.horizontal, PlyDesign.sectionHeaderSpacing)
    }
}
#endif
