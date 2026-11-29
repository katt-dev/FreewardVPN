import ActivityKit
import AppIntents
import SwiftUI
import WidgetKit

/// The connection in the Dynamic Island and on the lock screen. In order
/// of importance: on the right whether the VPN is on (a filled circle with
/// the power sign), off (an empty one) or connecting; on the left the
/// Freeward mark; in between the server and the ping. Buttons are plain
/// circles, so no word is ever squeezed.
@main
struct FreewardWidgets: WidgetBundle {
    var body: some Widget {
        FreewardLive() // the extension itself needs iOS 16.1, like Live Activities
    }
}

/// The Freeward mark: the cross with rounded ends and the slit down the
/// middle (brand/logo.svg), drawn as shapes so it is sharp at any size.
struct FreewardMark: View {
    var size: CGFloat

    var body: some View {
        let k = size / 1022
        ZStack {
            Path { p in
                p.addRoundedRect(
                    in: CGRect(x: 266.5 * k, y: 0, width: 267 * k, height: 1022 * k),
                    cornerSize: CGSize(width: 100 * k, height: 100 * k))
                p.addRoundedRect(
                    in: CGRect(x: 0, y: 229 * k, width: 800 * k, height: 253 * k),
                    cornerSize: CGSize(width: 88 * k, height: 88 * k))
            }
            .fill(Color.white)
            Rectangle()
                .fill(Color.black)
                .frame(width: 39 * k, height: size)
                .position(x: 400 * k, y: size / 2)
        }
        .frame(width: 800 * k, height: size)
    }
}

/// The state on the right: off, connecting, on. iOS swaps the symbol with
/// its own smooth animation when the state changes.
@available(iOS 16.1, *)
struct StateMark: View {
    let state: FreewardAttributes.ContentState
    var size: CGFloat

    private var name: String {
        if state.connecting { return "ellipsis.circle" }
        return state.on ? "power.circle.fill" : "power.circle"
    }

    var body: some View {
        let image = Image(systemName: name)
            .font(.system(size: size, weight: .semibold))
            .foregroundStyle(state.on || state.connecting ? Color.white : Color.white.opacity(0.55))
        if #available(iOS 17.0, *) {
            image
                .contentTransition(.symbolEffect(.replace))
                .animation(.spring(response: 0.5, dampingFraction: 0.8), value: name)
        } else {
            image
        }
    }
}

/// The server and the ping, never cut: they shrink a little instead.
@available(iOS 16.1, *)
struct Words: View {
    let state: FreewardAttributes.ContentState

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(state.on || state.connecting ? state.server : "Freeward VPN")
                .font(.headline)
                .lineLimit(1)
                .minimumScaleFactor(0.6)
            Text(state.quality)
                .font(.subheadline.monospacedDigit())
                .foregroundStyle(.secondary)
                .lineLimit(1)
                .minimumScaleFactor(0.6)
                .contentTransition(.numericText())
                .animation(.easeInOut(duration: 0.4), value: state.quality)
        }
    }
}

@available(iOS 16.1, *)
struct FreewardLive: Widget {
    var body: some WidgetConfiguration {
        ActivityConfiguration(for: FreewardAttributes.self) { context in
            let state = context.state
            HStack(spacing: 12) {
                FreewardMark(size: 30)
                Words(state: state)
                    .frame(maxWidth: .infinity, alignment: .leading)
                StateMark(state: state, size: 22)
                Buttons(state: state, big: 50)
            }
            .padding(16)
            .activityBackgroundTint(Color.black.opacity(0.88))
            .activitySystemActionForegroundColor(.white)
            .foregroundStyle(.white)
        } dynamicIsland: { context in
            let state = context.state
            return DynamicIsland {
                DynamicIslandExpandedRegion(.leading) {
                    FreewardMark(size: 26).padding(.leading, 6)
                }
                DynamicIslandExpandedRegion(.trailing) {
                    StateMark(state: state, size: 26).padding(.trailing, 6)
                }
                DynamicIslandExpandedRegion(.bottom) {
                    HStack(spacing: 12) {
                        Words(state: state)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        Buttons(state: state, big: 44)
                    }
                    .padding(.horizontal, 6)
                }
            } compactLeading: {
                FreewardMark(size: 18)
            } compactTrailing: {
                StateMark(state: state, size: 18)
            } minimal: {
                StateMark(state: state, size: 18)
            }
        }
    }
}

/// A big white circle with the power sign (disconnect while on or
/// connecting, connect while off) and, while on, a small grey circle to
/// switch the server.
@available(iOS 16.1, *)
private struct Buttons: View {
    let state: FreewardAttributes.ContentState
    var big: CGFloat = 50

    private func power(_ symbol: String) -> some View {
        Image(systemName: symbol)
            .font(.system(size: big * 0.42, weight: .bold))
            .foregroundStyle(.black)
            .frame(width: big, height: big)
            .background(Circle().fill(Color.white))
    }

    var body: some View {
        if #available(iOS 17.0, *) {
            HStack(spacing: 10) {
                if state.on {
                    Button(intent: FreewardNextIntent()) {
                        Image(systemName: "arrow.triangle.2.circlepath")
                            .font(.system(size: big * 0.34, weight: .semibold))
                            .foregroundStyle(.white)
                            .frame(width: big * 0.72, height: big * 0.72)
                            .background(Circle().fill(Color.white.opacity(0.18)))
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(state.nextLabel)
                    .transition(.scale.combined(with: .opacity))
                }
                if state.on || state.connecting {
                    Button(intent: FreewardStopIntent()) { power(state.connecting ? "xmark" : "power") }
                        .buttonStyle(.plain)
                        .accessibilityLabel(state.stopLabel)
                } else {
                    Button(intent: FreewardConnectIntent()) { power("power") }
                        .buttonStyle(.plain)
                        .accessibilityLabel(state.connectLabel)
                }
            }
            .animation(.spring(response: 0.45, dampingFraction: 0.85), value: state.on)
        }
    }
}
